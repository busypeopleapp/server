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

func TestInstance_MemberErased(t *testing.T) {
	user, erased, ws := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver func(context.Context, pgx.Tx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeWorkspaceMemberErased, mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).
		Return(nil).
		Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	env, err := messages.NewEnvelope(broker.ChannelChat.String(),
		&messages.WorkspaceMemberErased{WorkspaceID: ws, UserID: erased}, types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, deliver(t.Context(), nil, env))

	// The workspace's sockets learn whose data went, to drop it from their
	// caches.
	f := readFrame(t, conn)
	assert.Equal(t, realtime.FrameMemberErased, f.Type)
	assert.Equal(t, ws, *f.Workspace)
	assert.JSONEq(t, `{"user":"`+erased.String()+`"}`, string(f.Data))
}
