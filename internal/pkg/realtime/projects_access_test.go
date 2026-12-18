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

func TestInstance_ProjectsAccessChanged(t *testing.T) {
	user, ws, project := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver func(context.Context, pgx.Tx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelProjects, messages.TypeProjectsAccessChanged,
		mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).
		Return(nil).
		Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	event := func(to types.IDV7, lost []types.IDV7) *messages.Envelope {
		env, err := messages.NewEnvelope(broker.ChannelProjects.String(),
			&messages.ProjectsAccessChanged{WorkspaceID: ws, UserID: to, Lost: lost}, types.NullIDV7{})
		require.NoError(t, err)
		return env
	}

	// Another user's change does not reach the socket; the user's own,
	// sent next, is the first frame read.
	require.NoError(t, deliver(t.Context(), nil, event(types.NewIDV7Random(), []types.IDV7{project})))
	require.NoError(t, deliver(t.Context(), nil, event(user, []types.IDV7{project})))
	f := readFrame(t, conn)
	assert.Equal(t, realtime.FrameProjectsAccessChanged, f.Type)
	assert.Equal(t, ws, *f.Workspace)
	assert.JSONEq(t, `{"gained":[],"lost":["`+project.String()+`"]}`, string(f.Data))
}
