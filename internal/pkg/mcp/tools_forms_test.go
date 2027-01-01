package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
)

// The two steps of the form of examples/form.
const (
	dayStep = `{"version":1,"title":{"en_US":"Book a visit","fr_FR":"Réserver une visite"},"groups":[
		{"items":[{"type":"date","id":"day","label":{"en_US":"Day","fr_FR":"Jour"},"required":true,
			"messages":{"required":{"en_US":"Choose one","fr_FR":"Choisissez-en un"}}}]},
		{"items":[{"type":"submit","id":"next","label":{"en_US":"Next","fr_FR":"Suivant"},"icon":{"name":"bot"}},{"type":"cancel"}]}]}`
	timeStep = `{"version":1,"title":{"en_US":"Choose a time"},"groups":[
		{"items":[{"type":"select","id":"time","label":{"en_US":"Time","fr_FR":"Heure"},"required":true,
			"options":[{"id":"09:00","label":{"en_US":"9 am","fr_FR":"9 h"}}]}]},
		{"items":[{"type":"submit","id":"book","label":{"en_US":"Book"}},
			{"type":"submit","id":"pay","label":{"en_US":"Pay"},"people_only":true}]}]}`
)

// booking plays the chats for one form: it checks what is submitted as they
// do, and answers on the next read.
type booking struct {
	t    *testing.T
	form chats.BotForm
	// answer is what the integration answers, read once the form waits.
	answer func(*chats.BotForm)
	// apps are the apps the submissions came from.
	apps []string
}

func step(t *testing.T, raw string) *forms.Form {
	t.Helper()
	f, err := forms.Parse([]byte(raw), forms.MaxFormSize)
	require.NoError(t, err)
	return f
}

func newBooking(t *testing.T, m *mocks) *booking {
	t.Helper()
	b := &booking{t: t, form: chats.BotForm{
		ID: types.NewIDV7Random(), State: repository.ChatFormStateOpen, Name: "Visits", Form: step(t, dayStep),
		TimeZone: "Europe/Paris", ExpiresAt: time.Now().Add(time.Hour),
	}}
	m.chats.On("RequireEnabled", mock.Anything, mock.Anything).Return(nil).Maybe()
	m.chats.EXPECT().Form(mock.Anything, mock.Anything, b.form.ID, mock.Anything).RunAndReturn(b.read).Maybe()
	m.chats.EXPECT().SubmitForm(mock.Anything, mock.Anything, b.form.ID, mock.Anything, mock.Anything).
		RunAndReturn(b.submit).Maybe()
	return b
}

func (b *booking) read(
	context.Context, types.IDV7, types.IDV7, chats.Actor, ...pgx.Tx,
) (chats.BotForm, error) {
	if b.form.State == repository.ChatFormStateWaiting && b.answer != nil {
		b.form.State = repository.ChatFormStateOpen
		b.form.Errors, b.form.Values = nil, nil
		b.answer(&b.form)
		b.answer = nil
	}
	return b.form, nil
}

func (b *booking) submit(
	ctx context.Context, _, _ types.IDV7, s chats.FormSubmission, _ chats.Actor, _ ...pgx.Tx,
) (chats.BotForm, error) {
	if s.Number != b.form.Submission+1 {
		return chats.BotForm{}, chats.ErrFormSubmission
	}
	res, err := b.form.Form.Check(forms.Submission{Button: s.Button, Values: s.Values, Now: time.Now()})
	if errors.Is(err, forms.ErrNoSuchButton) {
		return chats.BotForm{}, chats.ErrNoSuchFormButton
	}
	require.NoError(b.t, err)
	if app := viaapp.FromContext(ctx); app != nil {
		b.apps = append(b.apps, app.Name)
		if res.Button.PeopleOnly {
			return chats.BotForm{}, chats.ErrPeopleOnly
		}
	}
	if len(res.Broken) > 0 {
		return chats.BotForm{}, &chats.BrokenRulesError{Fields: res.Broken}
	}
	b.form.Submission, b.form.State, b.form.Values = s.Number, repository.ChatFormStateWaiting, s.Values
	return b.form, nil
}

// formCall calls a tool that writes, as an app of the user.
func formCall(t *testing.T, h http.Handler, m *mocks, tool string, args, out any) toolResult {
	t.Helper()
	m.expectCaller(t, false, mcp.ScopeRead, mcp.ScopeWrite)
	m.expectToolCall()
	return call(t, h, tool, args, out)
}

// stepOf reads the step of a form given to an app.
func stepOf(t *testing.T, f mcp.Form) forms.Form {
	t.Helper()
	raw, err := json.Marshal(f.Step)
	require.NoError(t, err)
	var out forms.Form
	require.NoError(t, json.Unmarshal(raw, &out))
	return out
}

func Test_Forms_twoSteps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		h, m := getHandler(t)
		b := newBooking(t, m)
		id := b.form.ID.String()
		chatID, message := types.NewIDV7Random(), types.NewIDV7Random()
		m.chats.On("RequireReader", mock.Anything, mock.Anything, chatID, mock.Anything).
			Return(chats.ChatWithMember{ID: chatID, Name: "visits", Visibility: repository.ChatVisibilityPublic}, nil)
		m.chats.On("OpenForm", mock.Anything, mock.Anything, chatID, message, "book", mock.Anything).
			Return(b.form, true, nil).Once()

		var got mcp.Form
		res := formCall(t, h, m, "open_form", map[string]any{
			"channel": chatID.String(), "message": message.String(), "key": "book",
		}, &got)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, "open", got.State)
		assert.Equal(t, "Visits", got.Integration)
		assert.Equal(t, "Europe/Paris", got.TimeZone)
		first := stepOf(t, got)
		assert.Equal(t, forms.Text{"fr_FR": "Réserver une visite"}, first.Title, "in the user's language only")
		assert.Nil(t, first.Groups[1].Items[0].Icon, "the label says it all")
		assert.NotNil(t, b.form.Form.Groups[1].Items[0].Icon, "the form itself is as it was")
		assert.Equal(t, forms.Text{"fr_FR": "Choisissez-en un"}, first.Groups[0].Items[0].Messages[forms.RuleRequired])
		require.Len(t, m.calls, 1)
		assert.Equal(t, &oauth.Target{Type: "message", ID: message.String(), Label: "visits"}, m.calls[0].Target)

		submit := func(n int, button string, values map[string]any) (mcp.Form, toolResult) {
			var out mcp.Form
			sent := formCall(t, h, m, "submit_form", map[string]any{
				"form": id, "submission": n, "button": button, "values": values,
			}, &out)
			return out, sent
		}

		// The rules broken come by input, without the values.
		_, res = submit(1, "next", map[string]any{"day": "someday", "nope": "secret"})
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "- day: format")
		assert.Contains(t, toolText(res), "- nope: unknown")
		assert.NotContains(t, toolText(res), "someday")
		assert.NotContains(t, toolText(res), "secret")

		// The integration refuses the day.
		b.answer = func(f *chats.BotForm) {
			f.Values = json.RawMessage(`{"day":"2027-01-02"}`)
			f.Errors = map[string]forms.Text{"day": {"en_US": "No visits on weekends", "fr_FR": "Pas le week-end"}}
		}
		got, res = submit(1, "next", map[string]any{"day": "2027-01-02"})
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, "open", got.State)
		assert.Equal(t, map[string]string{"day": "Pas le week-end"}, got.Errors)
		assert.Equal(t, map[string]any{"day": "2027-01-02"}, got.Values)
		assert.Contains(t, got.Next, "Correct")

		// Then gives the second step.
		b.answer = func(f *chats.BotForm) { f.Form = step(t, timeStep) }
		got, res = submit(2, "next", map[string]any{"day": "2027-01-04"})
		require.False(t, res.IsError, toolText(res))
		second := stepOf(t, got)
		assert.Equal(t, forms.Text{"en_US": "Choose a time"}, second.Title, "in English when not translated")
		assert.Equal(t, forms.Text{"fr_FR": "9 h"}, second.Groups[0].Items[0].Options[0].Label)
		assert.Empty(t, got.Values)

		// A button for people is refused, whatever the values.
		_, res = submit(3, "pay", map[string]any{"time": "09:00"})
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "this button is for people")
		assert.Equal(t, oauth.OutcomeDenied, m.calls[len(m.calls)-1].Outcome)

		b.answer = func(f *chats.BotForm) {
			task := types.NewIDV7Random()
			f.State, f.Form = repository.ChatFormStateDone, nil
			f.Message = forms.Text{"en_US": "Booked", "fr_FR": "Réservé"}
			f.Open = &chats.ActionTarget{Type: chats.ActionTask, ID: &task, Number: 12}
		}
		got, res = submit(3, "book", map[string]any{"time": "09:00"})
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, "done", got.State)
		assert.Equal(t, "Réservé", got.Message)
		assert.Equal(t, int64(12), got.Opens.Number)
		assert.Nil(t, got.Step)
		assert.Equal(t, &oauth.Target{Type: "form", ID: id, Label: "Visits"}, m.calls[len(m.calls)-1].Target)
		for _, app := range b.apps {
			assert.Equal(t, "Claude", app)
		}
	})
}

func Test_SubmitForm_waits(t *testing.T) {
	submission := func(b *booking) map[string]any {
		return map[string]any{
			"form":       b.form.ID.String(),
			"submission": 1,
			"button":     "next",
			"values":     map[string]any{"day": "2027-01-04"},
		}
	}

	t.Run("no answer: get_form gives it later", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, m := getHandler(t)
			b := newBooking(t, m)
			start := time.Now()
			var got mcp.Form
			res := formCall(t, h, m, "submit_form", submission(b), &got)
			require.False(t, res.IsError, toolText(res))
			assert.Equal(t, "waiting", got.State)
			assert.Contains(t, got.Next, "get_form")
			assert.Equal(t, mcp.FormAnswerWait, time.Since(start))

			b.answer = func(f *chats.BotForm) { f.Failure = chats.FormFailureTimeout }
			m.expectCaller(t, false, mcp.ScopeRead)
			m.expectToolCall()
			res = call(t, h, "get_form", map[string]any{"form": b.form.ID.String()}, &got)
			require.False(t, res.IsError, toolText(res))
			assert.Equal(t, "open", got.State)
			assert.Equal(t, "timeout", got.Failure)
			assert.Contains(t, got.Next, "did not answer in time")
		})
	})

	t.Run("sent, then unreadable: no error, for the app not to send again", func(t *testing.T) {
		synctest.Test(t, func(t *testing.T) {
			h, m := getHandler(t)
			id := types.NewIDV7Random()
			m.chats.On("RequireEnabled", mock.Anything, mock.Anything).Return(nil)
			m.chats.On("SubmitForm", mock.Anything, mock.Anything, id, mock.Anything, mock.Anything).
				Return(chats.BotForm{ID: id, State: repository.ChatFormStateWaiting, Submission: 1}, nil).Once()
			m.chats.On("Form", mock.Anything, mock.Anything, id, mock.Anything).
				Return(chats.BotForm{}, errors.New("no database")).Once()
			var got mcp.Form
			res := formCall(t, h, m, "submit_form", map[string]any{
				"form": id.String(), "submission": 1, "button": "next",
			}, &got)
			require.False(t, res.IsError, toolText(res))
			assert.Equal(t, "waiting", got.State)
		})
	})
}

func Test_FormErrors(t *testing.T) {
	for err, want := range map[error]string{
		chats.ErrNoSuchForm:       "no such form",
		chats.ErrFormOver:         "over",
		chats.ErrFormWaiting:      "get_form",
		chats.ErrFormSubmission:   "plus one",
		chats.ErrFormValues:       "values",
		chats.ErrNoSuchFormButton: "submit",
		chats.ErrActionOver:       "expired",
		chats.ErrActionUnheard:    "does not answer now",
		chats.ErrForbidden:        "no longer in the conversation",
		chats.ErrReadOnly:         "read-only",
		errors.New("boom"):        "internal error",
	} {
		t.Run(err.Error(), func(t *testing.T) {
			h, m := getHandler(t)
			m.chats.On("RequireEnabled", mock.Anything, mock.Anything).Return(nil)
			m.chats.On("SubmitForm", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
				Return(chats.BotForm{}, err).Once()
			res := formCall(t, h, m, "submit_form", map[string]any{
				"form": types.NewIDV7Random().String(), "submission": 1, "button": "ok",
			}, nil)
			require.True(t, res.IsError)
			assert.Contains(t, toolText(res), want)
		})
	}
}

func Test_ReadMessages_buttons(t *testing.T) {
	chatID, bot, task := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	name := map[string]string{"en_US": "Refuse", "fr_FR": "Refuser"}
	past := time.Now().Add(-time.Hour)
	payload, err := json.Marshal(map[string]any{"dimmed": true, "actions": []chats.Action{
		{Name: name, Target: chats.ActionTarget{Type: chats.ActionForm, Key: "refuse", Form: step(t, dayStep)}},
		{Name: name, Target: chats.ActionTarget{Type: chats.ActionCallback, Key: "old"}, ExpiresAt: &past},
		{Name: name, Target: chats.ActionTarget{Type: chats.ActionForm, Key: "once"}, Once: true,
			Used: &chats.ActionUse{By: userID, At: past}},
		{Name: name, Target: chats.ActionTarget{Type: chats.ActionTask, ID: &task, Number: 12}},
		{Name: name, Disabled: true, Icon: &forms.Icon{Name: "check"}},
		{Name: name, Target: chats.ActionTarget{Type: chats.ActionSettings}},
	}})
	require.NoError(t, err)
	for _, admin := range []bool{false, true} {
		h, m := getHandler(t)
		m.expectCaller(t, admin, mcp.ScopeRead)
		m.expectToolCall()
		m.expectNicknames(false)
		m.chats.On("RequireReader", mock.Anything, mock.Anything, chatID, mock.Anything).
			Return(chats.ChatWithMember{ID: chatID, Visibility: repository.ChatVisibilityPublic}, nil).Once()
		m.users.On("Get", mock.Anything, bot).Return(nil, errors.New("no names")).Maybe()
		m.chats.On("Messages", mock.Anything, mock.Anything, chatID, mock.Anything, mock.Anything).
			Return([]chats.Message{{ID: types.NewIDV7Random(), Chat: chatID, Author: &bot, Seq: 1,
				Kind: repository.ChatMessageKindText, Body: "hi", CreatedAt: time.Now(), Payload: payload}}, nil).Once()
		var out mcp.ReadMessagesOutput
		res := call(t, h, "read_messages", map[string]any{"channel": chatID.String()}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.True(t, out.Messages[0].Dimmed)
		got := out.Messages[0].Buttons
		if admin {
			require.Len(t, got, 6)
			assert.Equal(t, "settings", got[5].Does)
			continue
		}
		require.Len(t, got, 5, "the settings are for admins")
		assert.Equal(t, mcp.Button{Name: "Refuser", Does: "form", Key: "refuse", State: mcp.ButtonUsable}, got[0])
		assert.Equal(t, mcp.ButtonExpired, got[1].State)
		assert.Equal(t, mcp.ButtonUsed, got[2].State)
		assert.Equal(t, userID.String(), got[2].UsedBy.ID)
		assert.Equal(t, int64(12), got[3].Number)
		assert.Equal(t, task.String(), got[3].ID)
		assert.Equal(t, mcp.Button{Name: "Refuser", State: mcp.ButtonDisabled}, got[4])
	}
}
