package chats_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	projectsMocks "busypeople.tech/server/testhelpers/mocks/internals/projects"
	usersMocks "busypeople.tech/server/testhelpers/mocks/internals/users"
)

// botForms runs forms on real SQL, and keeps what the bot and the apps of
// people are told.
type botForms struct {
	*botCalls

	message types.IDV7
	bot     chats.Actor
	in      integrations.Integration
	// heard are the changes told to the bot, and frames the states told to
	// apps.
	heard  []integrationevents.Change
	frames []string
}

// hearingForms is a set up integration that hears of its forms.
func hearingForms() integrations.Integration {
	return integrations.Integration{SetUp: true, Manifest: integrations.Manifest{
		Name:   "Minutes",
		Scopes: []integrations.Scope{integrations.ScopeChatsRead, integrations.ScopeChatsWrite},
		Events: []integrations.Event{integrations.EventFormOpened, integrations.EventFormSubmitted},
	}}
}

// formWith is a form of one required text, or of the items given, with a
// button named ok, which has okIcon.
func formWith(t *testing.T, items ...string) *forms.Form {
	t.Helper()
	if len(items) == 0 {
		items = []string{`{"type":"text","id":"title","label":{"en_US":"Title"},"required":true}`}
	}
	f, err := forms.Parse([]byte(`{"version":1,"title":{"en_US":"Ask"},"context":"secret","groups":[{"items":[`+
		strings.Join(
			items,
			",",
		)+`,{"type":"submit","id":"ok","label":{"en_US":"OK"},"icon":{"name":"bot","position":"right"}}]}]}`), forms.MaxFormSize)
	require.NoError(t, err)
	return f
}

// okIcon is the icon of the button of a [formWith].
func okIcon() *forms.Icon { return &forms.Icon{Name: "bot", Position: forms.IconRight} }

func formButton(key string, f *forms.Form) chats.Action {
	return named(chats.ActionTarget{Type: chats.ActionForm, Key: key, Form: f})
}

func newBotForms(t *testing.T) *botForms {
	t.Helper()
	calls := newBotCalls(t)
	testhelpers.RunMigration(t, calls.tx, "20261230181511_add_bot_forms.sql")
	f := &botForms{botCalls: calls, message: types.NewIDV7Random(), bot: chats.Actor{User: calls.minutes, Bot: true}}
	f.in = hearingForms()
	f.in.Manifest.Events = append(f.in.Manifest.Events, integrations.EventMessageAction)
	require.NoError(t, f.tx.QueryRow(t.Context(), `SELECT id FROM integrations WHERE bot = $1`, f.minutes).
		Scan(&f.in.ID))
	once := formButton("once", formWith(t))
	once.Once = true
	f.exec(t, `INSERT INTO chats_messages (workspace, id, chat, seq, author, kind, body, payload)
		VALUES ($1, $2, $3, 1, $4, 'text', 'hi', $5)`, f.ws, f.message, f.channel, f.minutes,
		payloadOf(t, formButton("ask", formWith(t)), formButton("asked", nil), once))
	f.exec(t, `INSERT INTO chats_members (workspace, chat, "user") VALUES ($1, $2, $3)`, f.ws, f.channel, f.minutes)
	f.exec(t, `UPDATE chats SET last_seq = 1 WHERE id = $1`, f.channel)

	m := f.m
	m.callBots.EXPECT().BotIntegration(mock.Anything, f.ws, f.minutes, mock.Anything).Return(f.in, nil).Maybe()
	m.callBots.EXPECT().Availability(mock.Anything, f.ws).Return(nil).Maybe()
	m.users.ExpectedCalls = nil
	for _, id := range []types.IDV7{f.ada, f.bob} {
		u := usersMocks.NewUser(t)
		u.On("Locale").Return(i18n.DefaultLocale).Maybe()
		u.On("TimeZone").Return(new("Europe/Paris")).Maybe()
		m.users.On("Get", mock.Anything, id, mock.Anything).Return(u, nil).Maybe()
		m.users.On("Get", mock.Anything, id).Return(u, nil).Maybe()
	}
	paris, err := time.LoadLocation("Europe/Paris")
	require.NoError(t, err)
	m.workHours.On("Location", mock.Anything, f.ws, mock.Anything).Return(paris, nil).Maybe()
	m.integrations.ExpectedCalls = nil
	m.integrations.EXPECT().Publish(mock.Anything, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ pgx.Tx, c integrationevents.Change) error {
			if strings.HasPrefix(c.Type, "form.") || c.Type == integrationevents.MessageAction {
				f.heard = append(f.heard, c)
			}
			return nil
		}).Maybe()
	m.realtime.EXPECT().Relay(mock.Anything, f.ws, mock.Anything, mock.Anything).
		RunAndReturn(func(_ context.Context, _ types.IDV7, to []types.IDV7, frame realtime.Frame) error {
			var data struct {
				State string `json:"state"`
			}
			require.NoError(t, json.Unmarshal(frame.Data, &data))
			assert.Equal(t, realtime.FrameFormUpdated, frame.Type)
			assert.Len(t, to, 1)
			f.frames = append(f.frames, data.State)
			return nil
		}).Maybe()
	return f
}

func (f *botForms) open(t *testing.T, key string, who types.IDV7) chats.BotForm {
	t.Helper()
	out, created, err := f.OpenForm(t.Context(), f.ws, f.channel, f.message, key, chats.Actor{User: who})
	require.NoError(t, err)
	require.True(t, created)
	return out
}

func (f *botForms) submit(t *testing.T, id types.IDV7, n int32, who types.IDV7, values string) (chats.BotForm, error) {
	t.Helper()
	return f.SubmitForm(t.Context(), f.ws, id, chats.FormSubmission{
		Number: n, Button: "ok", Values: json.RawMessage(values),
	}, chats.Actor{User: who})
}

func (f *botForms) answer(t *testing.T, id types.IDV7, a *forms.Answer) error {
	t.Helper()
	return f.AnswerForm(t.Context(), f.ws, id, a, f.bot)
}

func (f *botForms) read(t *testing.T, id, who types.IDV7) chats.BotForm {
	t.Helper()
	out, err := f.Form(t.Context(), f.ws, id, chats.Actor{User: who})
	require.NoError(t, err)
	return out
}

func Test_BotForms_twoSteps_SQL(t *testing.T) {
	f := newBotForms(t)
	form := f.open(t, "ask", f.ada)
	assert.Equal(t, repository.ChatFormStateOpen, form.State)
	assert.Equal(t, "Minutes", form.Name)
	require.NotNil(t, form.Form)
	assert.Empty(t, form.Form.Context, "the context is for the bot only")
	assert.Equal(t, okIcon(), form.Form.Groups[0].Items[1].Icon)
	assert.Empty(t, f.heard, "the bot is not asked for a form it gave")

	again, created, err := f.OpenForm(t.Context(), f.ws, f.channel, f.message, "ask", chats.Actor{User: f.ada})
	require.NoError(t, err)
	assert.False(t, created)
	assert.Equal(t, form.ID, again.ID)
	assert.NotEqual(t, form.ID, f.open(t, "ask", f.bob).ID, "each person has their own")

	// The rules are broken: nothing changes.
	_, err = f.submit(t, form.ID, 1, f.ada, `{}`)
	var broken *chats.BrokenRulesError
	require.ErrorAs(t, err, &broken)
	assert.Equal(t, map[string][]forms.Rule{"title": {forms.RuleRequired}}, broken.Fields)
	assert.Empty(t, f.heard)

	sent, err := f.submit(t, form.ID, 1, f.ada, `{"title":"One"}`)
	require.NoError(t, err)
	assert.Equal(t, repository.ChatFormStateWaiting, sent.State)
	require.Len(t, f.heard, 1)
	assert.Equal(t, integrationevents.FormSubmitted, f.heard[0].Type)
	assert.Equal(t, []types.IDV7{f.minutes}, f.heard[0].Users)
	obj, ok := f.heard[0].Data.(integrations.FormObject)
	require.True(t, ok)
	assert.Equal(t, integrations.FormObject{
		Form: form.ID, Submission: 1, Key: "ask", Chat: f.channel, Message: f.message, Locale: "en_US",
		TimeZone: "Europe/Paris", Button: "ok", Values: map[string]any{"title": "One"}, Context: "secret",
	}, obj)
	_, err = f.submit(t, form.ID, 2, f.ada, `{"title":"One"}`)
	require.ErrorIs(t, err, chats.ErrFormWaiting)

	// The bot refuses a value: what was typed stays.
	require.ErrorIs(t, f.answer(t, form.ID, &forms.Answer{Result: forms.ResultDone}), chats.ErrFormAnswered)
	var invalid *chats.InvalidFormError
	require.ErrorAs(t, f.answer(t, form.ID, &forms.Answer{Submission: 1, Result: forms.ResultErrors,
		Errors: map[string]forms.Text{"nope": {"en_US": "No"}}}), &invalid)
	require.NoError(t, f.answer(t, form.ID, &forms.Answer{Submission: 1, Result: forms.ResultErrors,
		Errors: map[string]forms.Text{"title": {"en_US": "Taken"}}}))
	got := f.read(t, form.ID, f.ada)
	assert.Equal(t, repository.ChatFormStateOpen, got.State)
	assert.Equal(t, "Taken", got.Errors["title"]["en_US"])
	assert.JSONEq(t, `{"title":"One"}`, string(got.Values))
	assert.Equal(t, "Europe/Paris", got.TimeZone)
	require.ErrorIs(t, f.answer(t, form.ID, &forms.Answer{Submission: 1, Result: forms.ResultDone}),
		chats.ErrFormAnswered)

	// Then gives a second step, which starts empty.
	_, err = f.submit(t, form.ID, 1, f.ada, `{"title":"Two"}`)
	require.ErrorIs(t, err, chats.ErrFormSubmission)
	_, err = f.submit(t, form.ID, 2, f.ada, `{"title":"Two"}`)
	require.NoError(t, err)
	require.NoError(t, f.answer(t, form.ID, &forms.Answer{Submission: 2, Result: forms.ResultForm,
		Form: formWith(t, `{"type":"number","id":"count","label":{"en_US":"Count"}}`)}))
	got = f.read(t, form.ID, f.ada)
	assert.Equal(t, "count", got.Form.Groups[0].Items[0].ID)
	assert.Equal(t, okIcon(), got.Form.Groups[0].Items[1].Icon)
	assert.Empty(t, got.Values)
	assert.Empty(t, got.Errors)

	// And closes it, keeping nothing of what was typed.
	_, err = f.submit(t, form.ID, 3, f.ada, `{"count":3}`)
	require.NoError(t, err)
	require.NoError(t, f.answer(t, form.ID, &forms.Answer{Submission: 3, Result: forms.ResultDone,
		Message: forms.Text{"en_US": "Thanks"},
		Open:    &forms.Open{Type: forms.OpenURL, URL: "https://bot.example.com/3"}}))
	got = f.read(t, form.ID, f.ada)
	assert.Equal(t, repository.ChatFormStateDone, got.State)
	assert.Equal(t, "Thanks", got.Message["en_US"])
	assert.Equal(t, "https://bot.example.com/3", got.Open.URL)
	assert.Nil(t, got.Form)
	assert.Empty(t, got.Values)
	assert.Equal(t, []string{"waiting", "open", "waiting", "open", "waiting", "done"}, f.frames)
	_, err = f.submit(t, form.ID, 4, f.ada, `{}`)
	require.ErrorIs(t, err, chats.ErrFormOver)
	require.ErrorIs(t, f.answer(t, form.ID, &forms.Answer{Submission: 3, Result: forms.ResultDone}), chats.ErrFormOver)
	assert.NotEqual(t, form.ID, f.open(t, "ask", f.ada).ID, "the button opens another")
}

func Test_BotForms_asked_SQL(t *testing.T) {
	f := newBotForms(t)
	form := f.open(t, "asked", f.ada)
	assert.Equal(t, repository.ChatFormStateWaiting, form.State)
	assert.Nil(t, form.Form)
	require.Len(t, f.heard, 1)
	assert.Equal(t, integrationevents.FormOpened, f.heard[0].Type)
	require.NoError(t, f.answer(t, form.ID, &forms.Answer{Result: forms.ResultForm, Form: formWith(t)}))
	assert.Equal(t, repository.ChatFormStateOpen, f.read(t, form.ID, f.ada).State)

	// A bot that does not answer: the form failed, or comes back.
	never := f.open(t, "asked", f.bob)
	_, err := f.submit(t, form.ID, 1, f.ada, `{"title":"One"}`)
	require.NoError(t, err)
	n, err := f.SweepForms(t.Context(), time.Now())
	require.NoError(t, err)
	assert.Zero(t, n)
	n, err = f.SweepForms(t.Context(), time.Now().Add(2*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, 2, n)
	assert.Equal(t, repository.ChatFormStateFailed, f.read(t, never.ID, f.bob).State)
	got := f.read(t, form.ID, f.ada)
	assert.Equal(t, repository.ChatFormStateOpen, got.State)
	assert.Equal(t, chats.FormFailureTimeout, got.Failure)
	assert.JSONEq(t, `{"title":"One"}`, string(got.Values))

	// A late answer is taken while nothing else was sent.
	require.NoError(t, f.answer(t, form.ID, &forms.Answer{Submission: 1, Result: forms.ResultForm, Form: formWith(t)}))
	assert.Empty(t, f.read(t, form.ID, f.ada).Failure)

	// Left for an hour, it is deleted.
	f.frames = nil
	_, err = f.SweepForms(t.Context(), time.Now().Add(chats.FormTTL+time.Minute))
	require.NoError(t, err)
	assert.Equal(t, []string{chats.FormStateExpired}, f.frames)
	_, err = f.Form(t.Context(), f.ws, form.ID, chats.Actor{User: f.ada})
	require.ErrorIs(t, err, chats.ErrNoSuchForm)
}

func Test_BotForms_once_SQL(t *testing.T) {
	f := newBotForms(t)
	first, second := f.open(t, "once", f.ada), f.open(t, "once", f.bob)
	_, err := f.submit(t, first.ID, 1, f.ada, `{"title":"One"}`)
	require.NoError(t, err)
	require.NoError(t, f.answer(t, first.ID, &forms.Answer{Submission: 1, Result: forms.ResultDone}))

	list, err := f.Messages(t.Context(), f.ws, f.channel, chats.Actor{User: f.bob}, chats.MessagesParams{})
	require.NoError(t, err)
	require.Len(t, list, 1)
	msg := list[0]
	assert.NotContains(t, string(msg.Payload), "secret")
	var p struct {
		Actions []chats.Action `json:"actions"`
	}
	require.NoError(t, json.Unmarshal(msg.Payload, &p))
	require.NotNil(t, p.Actions[2].Used)
	assert.Equal(t, f.ada, p.Actions[2].Used.By)
	_, err = f.submit(t, second.ID, 1, f.bob, `{"title":"Two"}`)
	require.ErrorIs(t, err, chats.ErrActionOver)
	_, _, err = f.OpenForm(t.Context(), f.ws, f.channel, f.message, "once", chats.Actor{User: f.bob})
	require.ErrorIs(t, err, chats.ErrActionOver)

	// The context stays in what is stored, for the next person's submission.
	var stored string
	require.NoError(t, f.tx.QueryRow(t.Context(), `SELECT payload::TEXT FROM chats_messages WHERE id = $1`, f.message).
		Scan(&stored))
	assert.Contains(t, stored, "secret")
}

// Test_BotRemoved_SQL: the buttons of a bot that is no longer in the chat
// are refused, change nothing, and work again once it is back.
func Test_BotRemoved_SQL(t *testing.T) {
	f := newBotForms(t)
	once := callback("click")
	once.Once = true
	message := types.NewIDV7Random()
	f.exec(t, `INSERT INTO chats_messages (workspace, id, chat, seq, author, kind, body, payload)
		VALUES ($1, $2, $3, 2, $4, 'text', 'hi', $5)`, f.ws, message, f.channel, f.minutes, payloadOf(t, once))
	f.exec(t, `UPDATE chats SET last_seq = 2 WHERE id = $1`, f.channel)
	filling := f.open(t, "ask", f.ada)

	use := func() error {
		return f.UseAction(t.Context(), f.ws, f.channel, message, "click", chats.Actor{User: f.bob})
	}
	openForm := func(key string, who types.IDV7) error {
		_, _, err := f.OpenForm(t.Context(), f.ws, f.channel, f.message, key, chats.Actor{User: who})
		return err
	}
	submit := func() error {
		_, err := f.submit(t, filling.ID, 1, f.ada, `{"title":"One"}`)
		return err
	}
	refused := func(t *testing.T, want error) {
		t.Helper()
		f.heard, f.frames = nil, nil
		require.ErrorIs(t, use(), want)
		require.ErrorIs(t, openForm("ask", f.bob), want)
		require.ErrorIs(t, openForm("asked", f.bob), want)
		require.ErrorIs(t, submit(), want)
		assert.Empty(t, f.heard)
		assert.Empty(t, f.frames)
		got := f.read(t, filling.ID, f.ada)
		assert.Equal(t, repository.ChatFormStateOpen, got.State, "the form stays open")
		assert.Zero(t, got.Submission)
		var used bool
		require.NoError(t, f.tx.QueryRow(t.Context(),
			`SELECT payload::TEXT LIKE '%"used"%' FROM chats_messages WHERE id = $1`, message).Scan(&used))
		assert.False(t, used, "the button still works")
	}

	f.exec(t, `DELETE FROM chats_members WHERE chat = $1 AND "user" = $2`, f.channel, f.minutes)
	refused(t, chats.ErrActionUnheard)
	f.exec(t, `INSERT INTO chats_members (workspace, chat, "user") VALUES ($1, $2, $3)`, f.ws, f.channel, f.minutes)

	// In an archived chat, where the bot is still a member.
	f.exec(t, `UPDATE chats SET state = 'archived' WHERE id = $1`, f.channel)
	refused(t, chats.ErrReadOnly)
	f.exec(t, `UPDATE chats SET state = 'open' WHERE id = $1`, f.channel)

	require.NoError(t, use())
	require.NoError(t, openForm("ask", f.bob))
	require.NoError(t, openForm("asked", f.bob))
	require.NoError(t, submit())
	told := make([]string, 0, len(f.heard))
	for _, c := range f.heard {
		told = append(told, c.Type)
	}
	assert.Equal(t, []string{
		integrationevents.MessageAction, integrationevents.FormOpened, integrationevents.FormSubmitted,
	}, told)
	require.ErrorIs(t, use(), chats.ErrActionOver, "used once")
}

func Test_BotForms_ends_SQL(t *testing.T) {
	t.Run("canceled by its person, who alone sees it", func(t *testing.T) {
		f := newBotForms(t)
		form := f.open(t, "ask", f.ada)
		require.ErrorIs(t, f.CancelForm(t.Context(), f.ws, form.ID, chats.Actor{User: f.bob}), chats.ErrNoSuchForm)
		_, err := f.submit(t, form.ID, 1, f.bob, `{"title":"One"}`)
		require.ErrorIs(t, err, chats.ErrNoSuchForm)
		require.NoError(t, f.CancelForm(t.Context(), f.ws, form.ID, chats.Actor{User: f.ada}))
		require.NoError(t, f.CancelForm(t.Context(), f.ws, form.ID, chats.Actor{User: f.ada}))
		assert.Equal(t, []string{"canceled"}, f.frames)
		assert.Nil(t, f.read(t, form.ID, f.ada).Form)
	})

	t.Run("answered by another bot", func(t *testing.T) {
		f := newBotForms(t)
		form := f.open(t, "asked", f.ada)
		for _, who := range []chats.Actor{{User: f.other, Bot: true}, {User: f.ada}} {
			require.ErrorIs(t, f.AnswerForm(t.Context(), f.ws, form.ID, &forms.Answer{Result: forms.ResultDone}, who),
				chats.ErrNoSuchForm)
		}
	})

	t.Run("its person left the chat", func(t *testing.T) {
		f := newBotForms(t)
		form := f.open(t, "ask", f.ada)
		f.exec(t, `DELETE FROM chats_members WHERE chat = $1 AND "user" = $2`, f.channel, f.ada)
		_, err := f.submit(t, form.ID, 1, f.ada, `{"title":"One"}`)
		require.ErrorIs(t, err, chats.ErrForbidden)
	})

	t.Run("its message is deleted", func(t *testing.T) {
		f := newBotForms(t)
		form := f.open(t, "ask", f.ada)
		require.NoError(t, f.DeleteMessage(t.Context(), f.ws, f.channel, f.message, f.bot))
		assert.Equal(t, repository.ChatFormStateCanceled, f.read(t, form.ID, f.ada).State)
		assert.Equal(t, []string{"canceled"}, f.frames)
	})

	t.Run("its integration is removed", func(t *testing.T) {
		f := newBotForms(t)
		form := f.open(t, "asked", f.ada)
		f.exec(t, `UPDATE integrations SET removed_at = NOW() WHERE id = $1`, f.in.ID)
		_, err := f.SweepForms(t.Context(), time.Now())
		require.NoError(t, err)
		assert.Equal(t, repository.ChatFormStateCanceled, f.read(t, form.ID, f.ada).State)
	})
}

// A bot opens the topic of a task it sees, and puts a button there.
func Test_BotOpensTopic_SQL(t *testing.T) {
	f := newBotForms(t)
	f.m.workspaceSettings.On("Int", mock.Anything, f.ws, chats.WorkspaceMessageMaxLength).
		Return(int64(4000), nil).
		Maybe()
	project, task := types.NewIDV7Random(), types.NewIDV7Random()
	for private, member := range map[bool]bool{false: false, true: true} {
		p := projectsMocks.NewProject(t)
		p.On("Workspace").Return(f.ws).Maybe()
		p.On("Private").Return(private).Maybe()
		p.On("IsMember", mock.Anything, f.minutes).Return(member, nil).Maybe()
		p.On("IsMember", mock.Anything, f.other).Return(false, nil).Maybe()
		p.On("IsAdmin", mock.Anything, mock.Anything, mock.Anything).Return(false, nil).Maybe()
		f.m.projects.ExpectedCalls = nil
		f.m.projects.On("Get", mock.Anything, project).Return(p, nil)
		f.m.projects.On("GetTask", mock.Anything, task).Return(projects.Task{
			ID: task, Number: 12, Project: project, Name: "Ship it",
			CreatedBy: types.NewNullIDV7FromIDV7(&f.minutes), Assignee: types.NewNullIDV7FromIDV7(&f.ada),
		}, nil)

		topic, err := f.OpenTopic(t.Context(), f.ws, task, f.bot)
		require.NoError(t, err)
		assert.Equal(t, "#12 Ship it", topic.Name)
		require.NotNil(t, topic.Membership)
		again, err := f.OpenTopic(t.Context(), f.ws, task, f.bot)
		require.NoError(t, err)
		assert.Equal(t, topic.ID, again.ID)

		msg, err := f.Send(t.Context(), f.ws, topic.ID, chats.SendParams{
			ID: types.NewIDV7Random(), Body: "Ready?", Actor: f.bot,
			Actions: []chats.Action{formButton("ready", nil)},
		})
		require.NoError(t, err)
		_, created, err := f.OpenForm(t.Context(), f.ws, topic.ID, msg.ID, "ready", chats.Actor{User: f.ada})
		require.NoError(t, err, "the assignee is in the topic")
		assert.True(t, created)

		if private {
			_, err = f.OpenTopic(t.Context(), f.ws, task, chats.Actor{User: f.other, Bot: true})
			require.ErrorIs(t, err, chats.ErrNoSuchTask)
		}
	}
}
