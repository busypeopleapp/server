package realtime_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

func TestInstance_ProjectsFavoritesChanged(t *testing.T) {
	user, ws, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver func(context.Context, pgx.Tx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelProjects, messages.TypeProjectsFavoritesChanged,
		mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).
		Return(nil).
		Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	event := func(to types.IDV7, favorite bool) *messages.Envelope {
		env, err := messages.NewEnvelope(broker.ChannelProjects.String(), &messages.ProjectsFavoritesChanged{
			WorkspaceID: ws, UserID: to, ProjectID: project, Favorite: favorite,
		}, types.NullIDV7{})
		require.NoError(t, err)
		return env
	}

	// Another user's change does not reach the socket; the user's own,
	// sent next, is the first frame read.
	require.NoError(t, deliver(t.Context(), nil, event(types.NewIDV7Random(), false)))
	require.NoError(t, deliver(t.Context(), nil, event(user, true)))
	f := readFrame(t, conn)
	assert.Equal(t, realtime.FrameProjectsFavoritesChanged, f.Type)
	assert.Equal(t, ws, *f.Workspace)
	assert.JSONEq(t, `{"project":"`+project.String()+`","favorite":true}`, string(f.Data))
}
