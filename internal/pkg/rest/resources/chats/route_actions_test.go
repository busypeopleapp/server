package chats_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/integration/forms"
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
		Icon:   &chats.ActionIconInput{Name: "bot", Position: "right"},
		Target: &chats.ActionTargetInput{Type: "callback", Key: "done"},
	}, {Name: map[string]string{"en_US": "Thanks"}, Disabled: true}}
	want := []module.Action{{
		Name: integrations.LocalizedText{"en_US": "Done"}, Style: module.ActionStyleInfo, Once: true,
		Icon:   &forms.Icon{Name: "bot", Position: forms.IconRight},
		Target: module.ActionTarget{Type: module.ActionCallback, Key: "done"},
	}, {Name: integrations.LocalizedText{"en_US": "Thanks"}, Disabled: true}}

	t.Run("posted", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().Send(mock.Anything, ws, chat, module.SendParams{
			ID: id, Body: "hi", Actions: want, Dimmed: true, Actor: module.Actor{User: me},
		}).Return(module.Message{ID: id}, nil).Once()
		_, err := r.HandlePostMessage(t.Context(), chats.PostMessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Body: "hi", Actions: in,
			Dimmed: true,
		})
		require.NoError(t, err)
	})

	files := []types.IDV7{types.NewIDV7Random(), types.NewIDV7Random()}
	for name, tc := range map[string]struct {
		body    string
		actions []chats.ActionInput
		files   []types.IDV7
		dimmed  *bool
		want    module.EditParams
	}{
		"the text only":            {"hi", nil, nil, nil, module.EditParams{Body: new("hi")}},
		"nothing: no text":         {"", nil, nil, nil, module.EditParams{Body: new("")}},
		"dimmed only":              {"", nil, nil, new(true), module.EditParams{Dimmed: new(true)}},
		"the text, as usual again": {"hi", nil, nil, new(false), module.EditParams{Body: new("hi"), Dimmed: new(false)}},
		"the buttons only":         {"", in, nil, nil, module.EditParams{Actions: want}},
		"the buttons removed":      {"", []chats.ActionInput{}, nil, nil, module.EditParams{Actions: []module.Action{}}},
		"both":                     {"hi", in, nil, nil, module.EditParams{Body: new("hi"), Actions: want}},
		"the files only":           {"", nil, files, nil, module.EditParams{Files: files}},
		"the files removed":        {"", nil, []types.IDV7{}, nil, module.EditParams{Files: []types.IDV7{}}},
	} {
		t.Run("edited: "+name, func(t *testing.T) {
			r, m := getInstance(t)
			m.EXPECT().EditMessage(mock.Anything, ws, chat, id, tc.want, module.Actor{User: me}).
				Return(module.Message{ID: id}, nil).Once()
			resp, err := r.HandlePatchMessage(t.Context(), chats.PatchMessageInput{
				AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id,
				Body: tc.body, Actions: tc.actions, Files: tc.files, Dimmed: tc.dimmed,
			})
			require.NoError(t, err)
			raw, err := json.Marshal(resp.Response)
			require.NoError(t, err)
			assert.Contains(t, string(raw), `"files":[]`, "always there, even none")
		})
	}
}

func Test_Resource_DimmedNotAllowed(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	r, m := getInstance(t)
	m.EXPECT().EditMessage(mock.Anything, ws, chat, id, mock.Anything, mock.Anything).
		Return(module.Message{}, module.ErrDimmedNotAllowed).Once()
	in := chats.PatchMessageInput{
		AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Dimmed: new(true),
	}
	encrypted := in
	encrypted.Ciphertext = []byte("x")
	for name, in := range map[string]chats.PatchMessageInput{"a person's": in, "encrypted": encrypted} {
		t.Run(name, func(t *testing.T) {
			_, err := r.HandlePatchMessage(t.Context(), in)
			restErr, ok := errors.AsType[*resterrors.Error](err)
			require.True(t, ok)
			assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
			assert.Contains(t, restErr.Fields, "dimmed")
		})
	}
}

func TestResources_MessageFiles(t *testing.T) {
	ws, me, chat, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	file := types.NewIDV7Random()
	patch := func(t *testing.T, err error) *resterrors.Error {
		t.Helper()
		r, m := getInstance(t)
		m.EXPECT().EditMessage(mock.Anything, ws, chat, id, mock.Anything, mock.Anything).
			Return(module.Message{}, err).Once()
		_, err = r.HandlePatchMessage(t.Context(), chats.PatchMessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id, Files: []types.IDV7{file},
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "files")
		return restErr
	}

	t.Run("the files refused are named", func(t *testing.T) {
		e := patch(t, &module.InvalidFilesError{Files: []types.IDV7{file}})
		require.NotNil(t, e.Data)
		assert.Equal(t, []string{file.String()}, e.Data.InvalidFiles)
	})

	t.Run("the limit is told", func(t *testing.T) {
		e := patch(t, &module.TooManyFilesError{Max: 10})
		require.NotNil(t, e.Data)
		assert.Equal(t, new(int64(10)), e.Data.MaxFiles)
		assert.Empty(t, e.Data.InvalidFiles)
	})

	t.Run("a voice message keeps its file", func(t *testing.T) {
		patch(t, module.ErrFilesFixed)
	})

	t.Run("an encrypted message too", func(t *testing.T) {
		r, _ := getInstance(t)
		_, err := r.HandlePatchMessage(t.Context(), chats.PatchMessageInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), ID: chat, MessageID: id,
			Ciphertext: []byte("x"), Files: []types.IDV7{},
		})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Contains(t, restErr.Fields, "files")
	})
}
