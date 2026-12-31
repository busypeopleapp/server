package chats_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	module "busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/rest/resources/chats"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandlePostTopic(t *testing.T) {
	ws, me, task, id := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("returns the topic", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().OpenTopic(mock.Anything, ws, task, module.Actor{User: me, WorkspaceAdmin: true}).
			Return(module.ChatWithMember{ID: id, Kind: repository.ChatKindTopic}, nil).Once()
		resp, err := r.HandlePostTopic(t.Context(), chats.PostTopicInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, true), Task: task,
		})
		require.NoError(t, err)
		out, ok := resp.Response.(chats.ChatOutput)
		require.True(t, ok)
		assert.Equal(t, "topic", out.Kind)
	})

	t.Run("a task the caller cannot see is not found", func(t *testing.T) {
		r, m := getInstance(t)
		m.EXPECT().OpenTopic(mock.Anything, ws, task, mock.Anything).
			Return(module.ChatWithMember{}, module.ErrNoSuchTask).Once()
		_, err := r.HandlePostTopic(t.Context(), chats.PostTopicInput{
			AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Task: task,
		})
		assert.Equal(t, resterrors.NotFound, restType(t, err))
	})

	t.Run("an integration needs to read tasks too", func(t *testing.T) {
		r, m := getInstance(t)
		in := chats.PostTopicInput{AuthenticatedWorkspaceUser: wsUser(t, ws, me, false), Task: task}
		with := func(scopes ...integrations.Scope) error {
			ctx := integrations.WithAccess(t.Context(), integrations.Access{Scopes: scopes})
			_, err := r.HandlePostTopic(ctx, in)
			return err
		}
		assert.Equal(t, resterrors.IntegrationScope, restType(t, with(integrations.ScopeChatsWrite)))
		m.EXPECT().OpenTopic(mock.Anything, ws, task, mock.Anything).
			Return(module.ChatWithMember{ID: id, Kind: repository.ChatKindTopic}, nil).Twice()
		require.NoError(t, with(integrations.ScopeChatsWrite, integrations.ScopeTasksRead))
		require.NoError(t, with(integrations.ScopeChatsWrite, integrations.ScopeTasksWrite))
	})
}
