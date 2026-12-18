package integrationevents_test

import (
	"errors"
	"testing"
	"time"

	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/authctx"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	cachestoreMocks "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
	integrationeventsMocks "busypeople.tech/server/testhelpers/mocks/internals/integrationevents"
)

type mocks struct {
	read   pgxmock.PgxConnIface
	write  pgxmock.PgxConnIface
	cache  *cachestoreMocks.Storer
	broker *integrationeventsMocks.Broker
}

func getInstance(t *testing.T) (*integrationevents.Instance, *mocks) {
	t.Helper()
	handler, read, write := testhelpers.GetTestDB(t)
	m := &mocks{
		read: read, write: write, cache: cachestoreMocks.NewStorer(t), broker: integrationeventsMocks.NewBroker(t),
	}
	return integrationevents.New(m.broker, m.cache, handler, zap.NewNop()), m
}

// cached answers whether a workspace has integrations from the cache.
func (m *mocks) cached(ws types.IDV7, has bool) {
	m.cache.On("Get", mock.Anything, integrationevents.ListeningKey(ws), mock.Anything).
		Run(func(args mock.Arguments) { *args.Get(2).(*bool) = has }).
		Return(nil).Once()
}

func Test_Instance_Publish(t *testing.T) {
	t.Run("a change, in its transaction", func(t *testing.T) {
		i, m := getInstance(t)
		ws, actor, chat, msg := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
		m.cached(ws, true)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		var got *messages.IntegrationSource
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything, mock.Anything).
			Run(func(args mock.Arguments) { got = args.Get(2).(*messages.IntegrationSource) }).
			Return(types.NewIDV7Random(), nil).Once()
		require.NoError(t, i.Publish(t.Context(), tx, integrationevents.Change{
			Workspace: ws, Type: integrationevents.MessageCreated, Actor: &actor, Scope: &chat, Object: msg,
			Data: map[string]string{"text": "hello"},
		}))
		require.NotNil(t, got)
		assert.Equal(t, ws, got.WorkspaceID)
		assert.Equal(t, "message.created", got.Event)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&actor), got.ActorID)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&chat), got.ScopeID)
		assert.Equal(t, msg, got.ObjectID)
		assert.JSONEq(t, `{"text":"hello"}`, string(got.Data))
		assert.WithinDuration(t, time.Now(), got.At, time.Minute)
	})

	t.Run("a workspace without integrations, nothing", func(t *testing.T) {
		i, m := getInstance(t)
		ws := types.NewIDV7Random()
		m.cached(ws, false)
		require.NoError(t, i.Publish(t.Context(), nil, integrationevents.Change{
			Workspace: ws, Type: integrationevents.FileCreated, Object: types.NewIDV7Random(),
		}))
		m.broker.AssertNotCalled(t, "Publish", mock.Anything, mock.Anything, mock.Anything)
	})

	t.Run("not cached, read and cached", func(t *testing.T) {
		i, m := getInstance(t)
		ws := types.NewIDV7Random()
		m.cache.On("Get", mock.Anything, integrationevents.ListeningKey(ws), mock.Anything).
			Return(errors.New("miss")).Once()
		m.write.ExpectQuery("-- name: WorkspaceHasIntegrations").WithArgs(ws).
			WillReturnRows(pgxmock.NewRows([]string{"exists"}).AddRow(true))
		m.cache.On("Set", mock.Anything, integrationevents.ListeningKey(ws), true, 10*time.Minute).Return(nil).Once()
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.Anything).
			Return(types.NewIDV7Random(), nil).Once()
		require.NoError(t, i.Publish(t.Context(), nil, integrationevents.Change{
			Workspace: ws, Type: integrationevents.FileDeleted, Object: types.NewIDV7Random(),
		}))
	})

	t.Run("a task's workspace, from its project", func(t *testing.T) {
		i, m := getInstance(t)
		ws, project := types.NewIDV7Random(), types.NewIDV7Random()
		m.write.ExpectQuery("-- name: SelectProjectLiveScope").WithArgs(project).
			WillReturnRows(pgxmock.NewRows([]string{"workspace", "private"}).AddRow(ws, false))
		m.cached(ws, true)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(s *messages.IntegrationSource) bool {
			return s.WorkspaceID == ws && s.Event == "task.updated" && len(s.Changes) == 1 && s.Changes[0] == "status"
		})).
			Return(types.NewIDV7Random(), nil).
			Once()
		require.NoError(t, i.Publish(t.Context(), nil, integrationevents.Change{
			Type:    integrationevents.TaskUpdated,
			Scope:   &project,
			Object:  types.NewIDV7Random(),
			Changes: []string{"status"},
		}))
	})

	t.Run("no workspace and no project", func(t *testing.T) {
		i, _ := getInstance(t)
		require.Error(t, i.Publish(t.Context(), nil, integrationevents.Change{Type: integrationevents.TaskCreated}))
	})

	t.Run("no actor, whoever the context names", func(t *testing.T) {
		i, m := getInstance(t)
		ws := types.NewIDV7Random()
		m.cached(ws, true)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(s *messages.IntegrationSource) bool {
			return !s.ActorID.Valid
		})).
			Return(types.NewIDV7Random(), nil).
			Once()
		ctx := authctx.WithUser(t.Context(), testhelpers.GetTestUser(t, types.NewIDV7Random()))
		require.NoError(t, i.Publish(ctx, nil, integrationevents.Change{
			Workspace: ws, Type: integrationevents.PageApproved, Object: types.NewIDV7Random(), NoActor: true,
		}))
	})

	t.Run("the actor defaults to nobody outside a request", func(t *testing.T) {
		i, m := getInstance(t)
		ws := types.NewIDV7Random()
		m.cached(ws, true)
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal, mock.MatchedBy(func(s *messages.IntegrationSource) bool {
			return !s.ActorID.Valid
		})).
			Return(types.NewIDV7Random(), nil).
			Once()
		require.NoError(t, i.Publish(t.Context(), nil, integrationevents.Change{
			Workspace: ws, Type: integrationevents.EventUpdated, Object: types.NewIDV7Random(),
		}))
	})
}
