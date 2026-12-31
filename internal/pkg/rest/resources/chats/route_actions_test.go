package chats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandlePostAction(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := chats.PostActionInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Key: "done",
	}

	t.Run("used", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().UseAction(mock.Anything, ws, chat, id, "done", module.Actor{User: me}).Return(nil).Once()
		_, err := r.HandlePostAction(t.Context(), in)
		require.NoError(t, err)
	})

	for err, want := range map[error]resterrors.ErrorType{
		module.ErrNoSuchAction:   resterrors.NotFound,
		module.ErrActionOver:     resterrors.ButtonOver,
		module.ErrActionUnheard:  resterrors.BotUnavailable,
		module.ErrForbidden:      resterrors.Forbidden,
		module.ErrMessageDeleted: resterrors.Conflict,
	} {
		t.Run(err.Error(), func(t *testing.T) {
			r, m := getInstance(t)
			m.EXPECT().UseAction(mock.Anything, ws, chat, id, "done", mock.Anything).Return(err).Once()
			_, got := r.HandlePostAction(t.Context(), in)
			assert.Equal(t, want, restType(t, got))
		})
	}
}

func Test_Resource_MessageActions(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	in := []chats.ActionInput{{
		Name: map[string]string{"en_US": "Done"}, Style: "info", Once: true,
		Target: &chats.ActionTargetInput{Type: "callback", Key: "done"},
	}, {Name: map[string]string{"en_US": "Thanks"}, Disabled: true}}
	want := []module.Action{{
		Name: integrations.LocalizedText{"en_US": "Done"}, Style: module.ActionStyleInfo, Once: true,
		Target: module.ActionTarget{Type: module.ActionCallback, Key: "done"},
	}, {Name: integrations.LocalizedText{"en_US": "Thanks"}, Disabled: true}}

	t.Run("posted", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Send(mock.Anything, ws, chat, module.SendParams{
			ID: id, Body: "hi", Actions: want, Actor: module.Actor{User: me},
		}).Return(module.Message{ID: id}, nil).Once()
		_, err := r.HandlePostMessage(t.Context(), chats.PostMessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Body: "hi", Actions: in,
		})
		require.NoError(t, err)
	})

	for name, tc := range map[string]struct {
		body    string
		actions []chats.ActionInput
		want    module.EditParams
	}{
		"the text only":       {"hi", nil, module.EditParams{Body: new("hi")}},
		"nothing: no text":    {"", nil, module.EditParams{Body: new("")}},
		"the buttons only":    {"", in, module.EditParams{Actions: want}},
		"the buttons removed": {"", []chats.ActionInput{}, module.EditParams{Actions: []module.Action{}}},
		"both":                {"hi", in, module.EditParams{Body: new("hi"), Actions: want}},
	} {
		t.Run("edited: "+name, func(t *testing.T) {
			r, m := getInstance(t)
			m.EXPECT().EditMessage(mock.Anything, ws, chat, id, tc.want, module.Actor{User: me}).
				Return(module.Message{ID: id}, nil).Once()
			_, err := r.HandlePatchMessage(t.Context(), chats.PatchMessageInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id,
				Body: tc.body, Actions: tc.actions,
			})
			require.NoError(t, err)
		})
	}
}
