package realtime_test

import (
	"context"
	"encoding/json"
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

func TestInstance_NotificationsRead(t *testing.T) {
	user, other, ws := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver broker.MessageHandler
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNotifications, messages.TypeNotificationsRead,
		mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	mine := connect(t, i, m, user, ws)
	theirs := connectSession(t, i, m, other, ws, types.NewIDV7Random(), true)

	env, err := messages.NewEnvelope(broker.ChannelNotifications.String(),
		&messages.NotificationsRead{WorkspaceID: ws, UserID: user}, types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, deliver(t.Context(), nil, env))

	f := readFrame(t, mine)
	assert.Equal(t, realtime.FrameNotificationsRead, f.Type)
	assert.Equal(t, env.ID, *f.ID)

	// The other member's next frame is the pong: they were told nothing.
	require.NoError(t, theirs.WriteJSON(realtime.Frame{Type: realtime.FramePing}))
	assert.Equal(t, realtime.FramePong, readFrame(t, theirs).Type)
}

func TestInstance_Notifications(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var deliver func(context.Context, pgx.Tx, *messages.Envelope) error
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNotifications, messages.TypeNotificationCreated,
		mock.Anything).
		Run(func(a mock.Arguments) { deliver, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	env, err := messages.NewEnvelope(broker.ChannelNotifications.String(),
		messages.NewNotificationCreated(ws, []types.IDV7{user}, "document.mention"), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, deliver(t.Context(), nil, env))

	f := readFrame(t, conn)
	assert.Equal(t, realtime.FrameNotification, f.Type)
	var data struct {
		Kind string `json:"kind"`
	}
	require.NoError(t, json.Unmarshal(f.Data, &data))
	assert.Equal(t, "document.mention", data.Kind)
}
