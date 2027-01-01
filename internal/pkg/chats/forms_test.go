package chats_test

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

var (
	formColumns = []string{
		"workspace", "id", "chat", "message", "key", "user", "integration", "bot", "state", "submission", "answered",
		"form", "filled", "problems", "notice", "failure", "opens", "deadline", "created_at", "updated_at",
	}
	formChangeColumns = []string{"workspace", "id", "user", "state", "submission"}
)

// formCase is a form open in a channel, for the mocks.
type formCase struct {
	ws, me, bot, id, message, integration types.IDV7
	c                                     testChat
	step                                  *forms.Form
}

func newFormCase(step *forms.Form) formCase {
	ws := types.NewIDV7Random()
	return formCase{
		ws: ws, me: types.NewIDV7Random(), bot: types.NewIDV7Random(), id: types.NewIDV7Random(),
		message: types.NewIDV7Random(), integration: types.NewIDV7Random(), c: actionChannel(ws), step: step,
	}
}

func (f formCase) rows(
	t *testing.T, m *mocks, state repository.ChatFormState, submission int32, answered bool,
) *pgxmock.Rows {
	t.Helper()
	var step []byte
	if f.step != nil && (state == repository.ChatFormStateOpen || state == repository.ChatFormStateWaiting) {
		var err error
		step, err = json.Marshal(f.step)
		require.NoError(t, err)
	}
	return m.write.NewRows(formColumns).AddRow(f.ws, f.id, f.c.id, f.message, "ask", f.me, f.integration, f.bot, state,
		submission, answered, step, []byte(nil), []byte(nil), []byte(nil), pgtype.Text{}, []byte(nil),
		pgtype.Timestamptz{}, time.Now(), time.Now())
}

// expectMessage expects the message of the form read, with its buttons.
func (f formCase) expectMessage(m *mocks, payload []byte) {
	expectLock(m, f.c, f.me, repository.ChatMemberRoleMember)
	m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(f.ws, f.message).
		WillReturnRows(testMessage{
			ws: f.ws, id: f.message, chat: f.c.id, seq: 3, author: &f.bot, body: "x", payload: payload,
		}.rows(m.write))
}

// expectHeard expects the check that the bot, in the chat, hears.
func (f formCase) expectHeard(m *mocks, in integrations.Integration) {
	in.ID = f.integration
	expectIntegrationOf(m, f.ws, f.bot, in, nil)
	expectSees(m, f.ws, f.c.id, f.bot, true)
	m.callBots.EXPECT().Availability(mock.Anything, f.ws).Return(nil).Maybe()
}

// expectPlace expects the language and the time zone of the person read.
func (f formCase) expectPlace(t *testing.T, m *mocks) {
	t.Helper()
	u := usersMocks.NewUser(t)
	u.On("Locale").Return(i18n.DefaultLocale).Maybe()
	u.On("TimeZone").Return((*string)(nil)).Maybe()
	m.users.On("Get", mock.Anything, f.me, mock.Anything).Return(u, nil).Once()
	m.workHours.On("Location", mock.Anything, f.ws, (*string)(nil)).Return(time.UTC, nil).Once()
}

// expectSubmission expects everything a submission reads before its values.
func (f formCase) expectSubmission(t *testing.T, m *mocks) {
	t.Helper()
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectChatForm :one").WithArgs(f.ws, f.id).
		WillReturnRows(f.rows(t, m, repository.ChatFormStateOpen, 0, true))
	f.expectMessage(m, payloadOf(t, formButton("ask", f.step)))
	m.write.ExpectQuery("-- name: SelectChatFormForUpdate").WithArgs(f.ws, f.id).
		WillReturnRows(f.rows(t, m, repository.ChatFormStateOpen, 0, true))
	f.expectHeard(m, hearingForms())
	f.expectPlace(t, m)
}

func (f formCase) submit(t *testing.T, i *chats.Instance, button, values string) error {
	t.Helper()
	_, err := i.SubmitForm(t.Context(), f.ws, f.id, chats.FormSubmission{
		Number: 1, Button: button, Values: json.RawMessage(values),
	}, chats.Actor{User: f.me})
	return err
}

func formsTold(m *mocks) []integrationevents.Change {
	var out []integrationevents.Change
	for _, call := range m.integrations.Calls {
		if c, ok := call.Arguments.Get(2).(integrationevents.Change); ok {
			out = append(out, c)
		}
	}
	return out
}

func TestInstance_OpenForm(t *testing.T) {
	t.Run("the form of the button", func(t *testing.T) {
		i, m := getInstance(t)
		f := newFormCase(formWith(t))
		m.write.ExpectBegin()
		f.expectMessage(m, payloadOf(t, formButton("ask", f.step)))
		f.expectHeard(m, hearingForms())
		f.expectPlace(t, m)
		m.write.ExpectQuery("-- name: SelectOngoingChatForm").WithArgs(f.ws, f.message, "ask", f.me).
			WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: InsertChatForm").WithArgs(anyArgs(11)...).
			WillReturnRows(f.rows(t, m, repository.ChatFormStateOpen, 0, true))
		m.write.ExpectCommit()
		opened := testhelpers.WatchMetric(t, "bp_chats_forms_opened_total")
		out, created, err := i.OpenForm(t.Context(), f.ws, f.c.id, f.message, "ask", chats.Actor{User: f.me})
		require.NoError(t, err)
		opened(1)
		assert.True(t, created)
		assert.Empty(t, out.Form.Context)
		assert.Equal(t, okIcon(), out.Form.Groups[0].Items[1].Icon)
		assert.Equal(t, "UTC", out.TimeZone)
		assert.Empty(t, formsTold(m))
	})

	t.Run("asked of the bot", func(t *testing.T) {
		i, m := getInstance(t)
		f := newFormCase(nil)
		m.write.ExpectBegin()
		f.expectMessage(m, payloadOf(t, formButton("ask", nil)))
		f.expectHeard(m, hearingForms())
		m.write.ExpectQuery("-- name: SelectOngoingChatForm").WithArgs(f.ws, f.message, "ask", f.me).
			WillReturnError(errNoRows)
		m.write.ExpectQuery("-- name: InsertChatForm").WithArgs(anyArgs(11)...).
			WillReturnRows(f.rows(t, m, repository.ChatFormStateWaiting, 0, false))
		f.expectPlace(t, m)
		m.write.ExpectCommit()
		_, _, err := i.OpenForm(t.Context(), f.ws, f.c.id, f.message, "ask", chats.Actor{User: f.me})
		require.NoError(t, err)
		told := formsTold(m)
		require.Len(t, told, 1)
		assert.Equal(t, integrationevents.FormOpened, told[0].Type)
	})

	t.Run("a bot that no longer hears", func(t *testing.T) {
		i, m := getInstance(t)
		f := newFormCase(nil)
		m.write.ExpectBegin()
		f.expectMessage(m, payloadOf(t, formButton("ask", nil)))
		in := hearingForms()
		in.Manifest.Events = []integrations.Event{integrations.EventFormSubmitted}
		expectIntegrationOf(m, f.ws, f.bot, in, nil)
		m.write.ExpectRollback()
		_, _, err := i.OpenForm(t.Context(), f.ws, f.c.id, f.message, "ask", chats.Actor{User: f.me})
		require.ErrorIs(t, err, chats.ErrActionUnheard)
	})

	t.Run("a callback is no form, and bots open none", func(t *testing.T) {
		i, m := getInstance(t)
		f := newFormCase(nil)
		m.write.ExpectBegin()
		f.expectMessage(m, payloadOf(t, callback("ask")))
		m.write.ExpectRollback()
		_, _, err := i.OpenForm(t.Context(), f.ws, f.c.id, f.message, "ask", chats.Actor{User: f.me})
		require.ErrorIs(t, err, chats.ErrNoSuchAction)
		_, _, err = i.OpenForm(t.Context(), f.ws, f.c.id, f.message, "ask", f.asBot())
		require.ErrorIs(t, err, chats.ErrForbidden)
	})
}

func (f formCase) asBot() chats.Actor {
	return chats.Actor{User: f.bot, Bot: true}
}

func TestInstance_SubmitForm(t *testing.T) {
	const (
		people = `{"type":"submit","id":"people","label":{"en_US":"Pay"},"people_only":true}`
		back   = `{"type":"submit","id":"back","label":{"en_US":"Back"},"validate":false}`
	)

	t.Run("sent to the bot, with the app it was filled in with", func(t *testing.T) {
		i, m := getInstance(t)
		f := newFormCase(formWith(t))
		f.expectSubmission(t, m)
		m.write.ExpectQuery("-- name: UpdateChatForm").WithArgs(anyArgs(11)...).
			WillReturnRows(f.rows(t, m, repository.ChatFormStateWaiting, 1, false))
		m.write.ExpectCommit()
		m.realtime.EXPECT().Relay(mock.Anything, f.ws, []types.IDV7{f.me}, mock.Anything).Return(nil).Once()
		ctx := viaapp.WithMark(t.Context(), viaapp.Mark{Name: "Helper"})
		_, err := i.SubmitForm(ctx, f.ws, f.id, chats.FormSubmission{
			Number: 1, Button: "ok", Values: json.RawMessage(`{"title":"One"}`),
		}, chats.Actor{User: f.me})
		require.NoError(t, err)
		told := formsTold(m)
		require.Len(t, told, 1)
		obj, ok := told[0].Data.(integrations.FormObject)
		require.True(t, ok)
		assert.Equal(t, "Helper", obj.ViaApp.Name)
		assert.Equal(t, "secret", obj.Context)
	})

	t.Run("a button for people refuses AI apps", func(t *testing.T) {
		i, m := getInstance(t)
		f := newFormCase(formWith(t, people))
		f.expectSubmission(t, m)
		m.write.ExpectRollback()
		_, err := i.SubmitForm(viaapp.WithMark(t.Context(), viaapp.Mark{Name: "Helper"}), f.ws, f.id,
			chats.FormSubmission{Number: 1, Button: "people", Values: json.RawMessage(`{}`)}, chats.Actor{User: f.me})
		require.ErrorIs(t, err, chats.ErrPeopleOnly)
	})

	for name, tc := range map[string]struct {
		button, values string
		want           error
	}{
		"an unknown button": {"nope", `{"title":"One"}`, chats.ErrNoSuchFormButton},
		"not an object":     {"ok", `[]`, chats.ErrFormValues},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			f := newFormCase(formWith(t))
			f.expectSubmission(t, m)
			m.write.ExpectRollback()
			require.ErrorIs(t, f.submit(t, i, tc.button, tc.values), tc.want)
		})
	}

	page, project := types.NewIDV7Random(), types.NewIDV7Random()
	picker := func(kind string) string {
		return fmt.Sprintf(`{"type":%q,"id":"pick","label":{"en_US":"Pick"}}`, kind)
	}
	picked := func(id types.IDV7) string { return fmt.Sprintf(`{"pick":%q}`, id) }
	expectPage := func(m *mocks, f formCase, viewer types.IDV7, err error) {
		m.documents.EXPECT().AccessDocumentInTx(mock.Anything, mock.Anything, f.ws, documents.Viewer{User: viewer},
			page, documents.LevelView).Return(documents.Document{}, documents.LevelView, err).Once()
	}
	for name, tc := range map[string]struct {
		kind   string
		id     types.IDV7
		expect func(m *mocks, f formCase)
		want   forms.Rule
	}{
		"a page the person does not see": {"page", page, func(m *mocks, f formCase) {
			expectPage(m, f, f.me, documents.ErrNoSuchDocument)
		}, forms.RuleNotFound},
		"a page the bot does not see": {"page", page, func(m *mocks, f formCase) {
			expectPage(m, f, f.me, nil)
			expectPage(m, f, f.bot, documents.ErrForbidden)
		}, forms.RuleBotAccess},
		"a project the person does not see": {"project", project, func(m *mocks, f formCase) {
			m.projects.EXPECT().VisibleProject(mock.Anything, projects.Actor{
				User: f.me, Workspace: projects.Admin(false),
			}, f.ws, project, mock.Anything).
				Return(nil, projects.ErrNoSuchProject).Once()
		}, forms.RuleNotFound},
		"someone who is not a member": {"member", page, func(m *mocks, f formCase) {
			m.workspaces.EXPECT().IsMember(mock.Anything, f.ws, page, mock.Anything).Return(false, nil).Once()
		}, forms.RuleNotFound},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			f := newFormCase(formWith(t, picker(tc.kind)))
			f.expectSubmission(t, m)
			tc.expect(m, f)
			m.write.ExpectRollback()
			var broken *chats.BrokenRulesError
			require.ErrorAs(t, f.submit(t, i, "ok", picked(tc.id)), &broken)
			assert.Equal(t, map[string][]forms.Rule{"pick": {tc.want}}, broken.Fields)
			assert.Empty(t, formsTold(m))
		})
	}

	t.Run("going back leaves out what is not seen", func(t *testing.T) {
		i, m := getInstance(t)
		f := newFormCase(formWith(t, picker("page"), back))
		f.expectSubmission(t, m)
		expectPage(m, f, f.me, documents.ErrNoSuchDocument)
		m.write.ExpectQuery("-- name: UpdateChatForm").WithArgs(anyArgs(11)...).
			WillReturnRows(f.rows(t, m, repository.ChatFormStateWaiting, 1, false))
		m.write.ExpectCommit()
		m.realtime.EXPECT().Relay(mock.Anything, f.ws, []types.IDV7{f.me}, mock.Anything).Return(nil).Once()
		require.NoError(t, f.submit(t, i, "back", picked(page)))
		obj, ok := formsTold(m)[0].Data.(integrations.FormObject)
		require.True(t, ok)
		assert.Empty(t, obj.Values)
	})
}

func TestInstance_AnswerForm(t *testing.T) {
	begin := func(t *testing.T, m *mocks, f formCase, state repository.ChatFormState, answered bool) {
		t.Helper()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectChatForm :one").WithArgs(f.ws, f.id).
			WillReturnRows(f.rows(t, m, state, 1, answered))
		m.write.ExpectQuery("-- name: SelectChatForUpdate").WithArgs(f.ws, f.c.id).WillReturnRows(f.c.rows(m.write))
		m.write.ExpectQuery("-- name: SelectChatFormForUpdate").WithArgs(f.ws, f.id).
			WillReturnRows(f.rows(t, m, state, 1, answered))
	}

	t.Run("the next step", func(t *testing.T) {
		i, m := getInstance(t)
		f := newFormCase(formWith(t))
		begin(t, m, f, repository.ChatFormStateWaiting, false)
		expectIntegrationOf(m, f.ws, f.bot, hearingForms(), nil)
		m.write.ExpectQuery("-- name: UpdateChatForm").WithArgs(anyArgs(11)...).
			WillReturnRows(f.rows(t, m, repository.ChatFormStateOpen, 1, true))
		m.write.ExpectCommit()
		m.realtime.EXPECT().Relay(mock.Anything, f.ws, []types.IDV7{f.me}, mock.Anything).Return(nil).Once()
		require.NoError(t, i.AnswerForm(t.Context(), f.ws, f.id,
			&forms.Answer{Submission: 1, Result: forms.ResultForm, Form: formWith(t)}, f.asBot()))
	})

	t.Run("a step whose picker needs another scope", func(t *testing.T) {
		i, m := getInstance(t)
		f := newFormCase(formWith(t))
		begin(t, m, f, repository.ChatFormStateWaiting, false)
		expectIntegrationOf(m, f.ws, f.bot, hearingForms(), nil)
		m.write.ExpectRollback()
		var invalid *chats.InvalidFormError
		require.ErrorAs(t, i.AnswerForm(t.Context(), f.ws, f.id, &forms.Answer{
			Submission: 1, Result: forms.ResultForm,
			Form: formWith(t, `{"type":"page","id":"p","label":{"en_US":"Page"}}`),
		}, f.asBot()), &invalid)
		assert.Equal(t, []string{"form: an input of type page needs the scope pages:read"}, invalid.Problems)
	})

	for name, tc := range map[string]struct {
		state    repository.ChatFormState
		answered bool
		number   int
		want     error
	}{
		"answered already": {repository.ChatFormStateOpen, true, 1, chats.ErrFormAnswered},
		"an older one":     {repository.ChatFormStateWaiting, false, 0, chats.ErrFormAnswered},
		"canceled":         {repository.ChatFormStateCanceled, false, 1, chats.ErrFormOver},
	} {
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			f := newFormCase(formWith(t))
			begin(t, m, f, tc.state, tc.answered)
			m.write.ExpectRollback()
			require.ErrorIs(t, i.AnswerForm(t.Context(), f.ws, f.id,
				&forms.Answer{Submission: tc.number, Result: forms.ResultDone}, f.asBot()), tc.want)
		})
	}
}

func TestInstance_SweepForms(t *testing.T) {
	i, m := getInstance(t)
	ws, now := types.NewIDV7Random(), time.Now()
	row := func(state repository.ChatFormState) []any {
		return []any{ws, types.NewIDV7Random(), types.NewIDV7Random(), state, int32(1)}
	}
	m.write.ExpectQuery("-- name: TimeOutChatForms").WithArgs(now).
		WillReturnRows(m.write.NewRows(formChangeColumns).AddRow(row(repository.ChatFormStateOpen)...))
	m.write.ExpectQuery("-- name: CancelChatFormsOfRemovedIntegrations").
		WillReturnRows(m.write.NewRows(formChangeColumns).AddRow(row(repository.ChatFormStateCanceled)...))
	m.write.ExpectQuery("-- name: DeleteOldChatForms").WithArgs(now.Add(-chats.FormTTL)).
		WillReturnRows(m.write.NewRows(formChangeColumns).
			AddRow(row(repository.ChatFormStateOpen)...).AddRow(row(repository.ChatFormStateDone)...))
	// Nobody is told of the one that was over.
	m.realtime.EXPECT().Relay(mock.Anything, ws, mock.Anything, mock.Anything).Return(nil).Times(3)
	timeouts := testhelpers.WatchMetric(t, "bp_chats_forms_timeouts_total")
	n, err := i.SweepForms(t.Context(), now)
	require.NoError(t, err)
	timeouts(1)
	assert.Equal(t, 4, n)
}

func TestInstance_Send_forms(t *testing.T) {
	ws, bot := types.NewIDV7Random(), types.NewIDV7Random()
	send := func(t *testing.T, in integrations.Integration, a chats.Action) *chats.InvalidActionsError {
		t.Helper()
		i, m := getInstance(t)
		c, id := actionChannel(ws), types.NewIDV7Random()
		expectMaxLength(m, ws, 4000)
		m.write.ExpectBegin()
		expectLock(m, c, bot, repository.ChatMemberRoleMember)
		m.write.ExpectQuery("-- name: SelectChatMessage :one").WithArgs(ws, id).WillReturnError(errNoRows)
		expectNoQuota(t, m, ws)
		expectIntegrationOf(m, ws, bot, in, nil)
		m.write.ExpectRollback()
		_, err := i.Send(t.Context(), ws, c.id, chats.SendParams{
			ID: id, Body: "hi", Actions: []chats.Action{a}, Actor: chats.Actor{User: bot, Bot: true},
		})
		var invalid *chats.InvalidActionsError
		require.ErrorAs(t, err, &invalid)
		return invalid
	}
	raw := func(form string) chats.Action {
		return named(chats.ActionTarget{Type: chats.ActionForm, Key: "ask", RawForm: json.RawMessage(form)})
	}

	t.Run("the manifest must ask for the events", func(t *testing.T) {
		assert.Equal(t, []string{"actions[0].target: the manifest must ask for the event form.submitted"},
			send(t, hearing(), raw("")).Problems)
		in := hearingForms()
		in.Manifest.Events = []integrations.Event{integrations.EventFormSubmitted}
		assert.Equal(t, []string{
			"actions[0].target: without a form, the manifest must ask for the event form.opened",
		}, send(t, in, raw("")).Problems)
	})

	t.Run("a wrong form is refused, with where", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Send(t.Context(), ws, types.NewIDV7Random(), chats.SendParams{
			ID: types.NewIDV7Random(), Body: "hi", Actions: []chats.Action{raw(`{"version":1}`)},
			Actor: chats.Actor{User: bot, Bot: true},
		})
		var invalid *chats.InvalidActionsError
		require.ErrorAs(t, err, &invalid)
		assert.Contains(t, invalid.Problems, "actions[0].target.form.title: required")
	})
}
