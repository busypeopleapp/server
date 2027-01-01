package chats_test

import (
	"encoding/json"
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	"busypeople.tech/server/pkg/integration/forms"
	"busypeople.tech/server/pkg/types"
)

func formOutput(t *testing.T, resp route.Response) chats.FormOutput {
	t.Helper()
	out, ok := resp.Response.(chats.FormOutput)
	require.True(t, ok)
	return out
}

func Test_Resource_HandlePostForm(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := chats.PostFormInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, true), ID: chat, MessageID: id, Key: "ask",
	}
	for created, want := range map[bool]int{true: http.StatusCreated, false: http.StatusOK} {
		r, m := getInstance(t)
		form := module.BotForm{ID: types.NewIDV7Random(), State: repository.ChatFormStateOpen, Name: "Minutes",
			TimeZone: "Europe/Paris",
			Form:     &forms.Form{Version: 1, Title: forms.Text{"en_US": "Ask"}}}
		m.EXPECT().OpenForm(mock.Anything, ws, chat, id, "ask", module.Actor{User: me}).
			Return(form, created, nil).Once()
		resp, err := r.HandlePostForm(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, want, resp.StatusCode)
		out := formOutput(t, resp)
		assert.Equal(t, form.ID, out.ID)
		assert.Equal(t, "Minutes", out.Integration.Name)
		assert.Equal(t, "Europe/Paris", out.TimeZone)
		assert.Contains(t, string(out.Form), `"Ask"`)
		// What there is not is null, never absent.
		raw, err := json.Marshal(out)
		require.NoError(t, err)
		for _, field := range []string{"values", "errors", "message", "failure", "open"} {
			assert.Contains(t, string(raw), `"`+field+`":null`)
		}
	}
}

func Test_Resource_HandlePostSubmission(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := chats.PostSubmissionInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, true), ID: id, Submission: 2, Button: "ok",
		Values: json.RawMessage(`{"title":"One"}`),
	}
	sent := module.FormSubmission{Number: 2, Button: "ok", Values: in.Values}

	t.Run("sent", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().SubmitForm(mock.Anything, ws, id, sent, module.Actor{User: me, WorkspaceAdmin: true}).
			Return(module.BotForm{ID: id, State: repository.ChatFormStateWaiting, Submission: 2}, nil).Once()
		resp, err := r.HandlePostSubmission(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusAccepted, resp.StatusCode)
		assert.Equal(t, "waiting", formOutput(t, resp).State)
	})

	t.Run("the rules broken, by input", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().SubmitForm(mock.Anything, ws, id, sent, mock.Anything).Return(module.BotForm{},
			&module.BrokenRulesError{Fields: map[string][]forms.Rule{"title": {forms.RuleRequired}}}).Once()
		_, err := r.HandlePostSubmission(t.Context(), in)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Equal(t, map[string][]string{"title": {"required"}}, restErr.Fields)
	})

	for err, want := range map[error]resterrors.ErrorType{
		module.ErrNoSuchForm:       resterrors.NotFound,
		module.ErrFormOver:         resterrors.FormOver,
		module.ErrFormWaiting:      resterrors.Conflict,
		module.ErrFormSubmission:   resterrors.Conflict,
		module.ErrActionOver:       resterrors.ButtonOver,
		module.ErrActionUnheard:    resterrors.BotUnavailable,
		module.ErrForbidden:        resterrors.Forbidden,
		module.ErrPeopleOnly:       resterrors.Forbidden,
		module.ErrFormValues:       resterrors.InvalidRequest,
		module.ErrNoSuchFormButton: resterrors.InvalidRequest,
	} {
		t.Run(err.Error(), func(t *testing.T) {
			r, m := getInstance(t)
			m.EXPECT().SubmitForm(mock.Anything, ws, id, sent, mock.Anything).Return(module.BotForm{}, err).Once()
			_, got := r.HandlePostSubmission(t.Context(), in)
			assert.Equal(t, want, restType(t, got))
		})
	}
}

func Test_Resource_HandleGetForm(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().Form(mock.Anything, ws, id, module.Actor{User: me}).Return(module.BotForm{
		ID: id, State: repository.ChatFormStateOpen, Failure: module.FormFailureTimeout,
		Errors: map[string]forms.Text{"title": {"en_US": "Taken"}},
		Open:   &module.ActionTarget{Type: module.ActionURL, URL: "https://example.com"},
	}, nil).Once()
	resp, err := r.HandleGetForm(t.Context(), chats.FormInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id,
	})
	require.NoError(t, err)
	out := formOutput(t, resp)
	assert.Equal(t, new("timeout"), out.Failure)
	assert.Equal(t, "Taken", out.Errors["title"].Text["en_US"])
	assert.JSONEq(t, `{"type":"url","url":"https://example.com"}`, string(out.Open))
}

// The command line app refused the forms with a field it does not know.
func Test_Resource_FormIcons(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	form := &forms.Form{Version: 1, Title: forms.Text{"en_US": "Ask"}, Groups: []forms.Group{{Items: []forms.Item{
		{
			Type: forms.TypeSubmit, ID: "ok", Label: forms.Text{"en_US": "OK"},
			Icon: &forms.Icon{Name: "bot", Position: forms.IconRight},
		},
		{Type: forms.TypeCancel, Icon: &forms.Icon{Name: "x"}},
	}}}}
	state := module.BotForm{ID: id, State: repository.ChatFormStateOpen, Form: form}
	for kind, shown := range map[string]bool{"web": true, "desktop": true, "unknown": true, "": true, "cli": false} {
		t.Run(kind, func(t *testing.T) {
			r, m := getInstance(t)
			user := wsUser(t, ws, me, false)
			user.Session.ClientKind = kind
			m.EXPECT().Form(mock.Anything, ws, id, mock.Anything).Return(state, nil).Once()
			m.EXPECT().OpenForm(mock.Anything, ws, id, id, "ask", mock.Anything).Return(state, true, nil).Once()
			m.EXPECT().SubmitForm(mock.Anything, ws, id, mock.Anything, mock.Anything).Return(state, nil).Once()

			read, err := r.HandleGetForm(t.Context(), chats.FormInput{AuthenticatedWorkspaceUser: user, ID: id})
			require.NoError(t, err)
			opened, err := r.HandlePostForm(t.Context(), chats.PostFormInput{
				AuthenticatedWorkspaceUser: user, ID: id, MessageID: id, Key: "ask",
			})
			require.NoError(t, err)
			sent, err := r.HandlePostSubmission(t.Context(), chats.PostSubmissionInput{
				AuthenticatedWorkspaceUser: user, ID: id, Submission: 1, Button: "ok",
			})
			require.NoError(t, err)
			for _, resp := range []route.Response{read, opened, sent} {
				got, errParse := forms.Parse(formOutput(t, resp).Form, forms.MaxFormSize)
				require.NoError(t, errParse)
				want := *form
				if !shown {
					want = form.WithoutIcons()
				}
				assert.Equal(t, want, *got)
			}
			assert.NotNil(t, form.Groups[0].Items[0].Icon, "the form itself is as it was")
		})
	}
}

func Test_Resource_HandleDeleteForm(t *testing.T) {
	ws, me, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().CancelForm(mock.Anything, ws, id, module.Actor{User: me}).Return(module.ErrNoSuchForm).Once()
	_, err := r.HandleDeleteForm(t.Context(), chats.FormInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: id,
	})
	assert.Equal(t, resterrors.NotFound, restType(t, err))
}

func Test_Resource_HandlePutForm(t *testing.T) {
	ws, bot, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := func(result string) chats.PutFormInput {
		return chats.PutFormInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, bot, false), ID: id, Submission: new(int32(0)), Result: result,
		}
	}

	t.Run("taken", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().AnswerForm(mock.Anything, ws, id, &forms.Answer{
			Result: forms.ResultDone, Message: forms.Text{"en_US": "Thanks"},
		}, module.Actor{User: bot}).Return(nil).Once()
		done := in("done")
		done.Message = json.RawMessage(`{"en_US":"Thanks"}`)
		_, err := r.HandlePutForm(t.Context(), done)
		require.NoError(t, err)
	})

	t.Run("everything wrong is told at once", func(t *testing.T) {
		r, _ := getInstance(t)
		wrong := in("form")
		wrong.Form = json.RawMessage(`{"version":1}`)
		_, err := r.HandlePutForm(t.Context(), wrong)
		restErr, ok := errors.AsType[*resterrors.Error](err)
		require.True(t, ok)
		assert.Equal(t, []string{"form.title: required", "form.groups: required"}, restErr.Details)
	})

	for err, want := range map[error]resterrors.ErrorType{
		module.ErrFormAnswered: resterrors.Conflict,
		module.ErrFormOver:     resterrors.FormOver,
		module.ErrNoSuchForm:   resterrors.NotFound,
		&module.InvalidFormError{Problems: []string{"open: the bot sees no such page"}}: resterrors.InvalidRequest,
	} {
		t.Run(err.Error(), func(t *testing.T) {
			r, m := getInstance(t)
			m.EXPECT().AnswerForm(mock.Anything, ws, id, mock.Anything, mock.Anything).Return(err).Once()
			_, got := r.HandlePutForm(t.Context(), in("done"))
			assert.Equal(t, want, restType(t, got))
		})
	}
}
