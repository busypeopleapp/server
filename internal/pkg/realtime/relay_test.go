package realtime_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestInstance_HandleClientFrames(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("a registered frame type reaches its handler with the socket's user", func(t *testing.T) {
		i, m := getInstance(t)
		got := make(chan realtime.Frame, 1)
		i.HandleClientFrames(realtime.FrameTyping, func(_ context.Context, u, w types.IDV7, f realtime.Frame) {
			assert.Equal(t, user, u)
			assert.Equal(t, ws, w)
			got <- f
		})
		conn := connect(t, i, m, user, ws)

		chat := types.NewIDV7Random()
		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FrameTyping, Workspace: &ws, Chat: &chat}))
		f := <-got
		assert.Equal(t, chat, *f.Chat)
	})

	t.Run("a frame about another workspace is refused", func(t *testing.T) {
		i, m := getInstance(t)
		i.HandleClientFrames(realtime.FrameTyping, func(context.Context, types.IDV7, types.IDV7, realtime.Frame) {
			t.Error("handler called")
		})
		conn := connect(t, i, m, user, ws)

		other := types.NewIDV7Random()
		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FrameTyping, Workspace: &other}))
		f := readFrame(t, conn)
		assert.Equal(t, realtime.FrameError, f.Type)
		assert.JSONEq(t, `{"code":"invalid_workspace"}`, string(f.Data))
	})

	t.Run("a removed handler makes the type unknown", func(t *testing.T) {
		i, m := getInstance(t)
		i.HandleClientFrames(realtime.FrameTyping, func(context.Context, types.IDV7, types.IDV7, realtime.Frame) {})
		i.RemoveClientFrames(realtime.FrameTyping)
		conn := connect(t, i, m, user, ws)

		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FrameTyping, Workspace: &ws}))
		assert.JSONEq(t, `{"code":"unknown_type"}`, string(readFrame(t, conn).Data))
	})
}

func TestInstance_Relay(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("delivers locally and publishes for the other instances", func(t *testing.T) {
		i, m := getInstance(t)
		conn := connect(t, i, m, user, ws)
		m.redis.On("Publish", mock.Anything, prefix+":relay:"+ws.String(), mock.MatchedBy(func(p []byte) bool {
			var r struct {
				Users []types.IDV7 `json:"users"`
			}
			return json.Unmarshal(p, &r) == nil && len(r.Users) == 1 && r.Users[0] == user
		})).Return(redis.NewIntResult(1, nil)).Once()

		relayed := testhelpers.WatchMetric(t, "bp_realtime_frames_relayed_total")
		require.NoError(t, i.Relay(t.Context(), ws, []types.IDV7{user}, realtime.Frame{Type: realtime.FrameTyping}))
		relayed(1)
		assert.Equal(t, realtime.FrameTyping, readFrame(t, conn).Type)
	})

	t.Run("frames relayed by other instances reach the local sockets", func(t *testing.T) {
		i, m := getInstance(t)
		m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
		m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
			Return(redis.NewStringSliceResult(nil, nil)).Maybe()
		require.NoError(t, i.Start())
		conn := connect(t, i, m, user, ws)

		payload, err := json.Marshal(map[string]any{
			"origin":    types.NewIDV7Random(),
			"workspace": ws,
			"users":     []types.IDV7{user},
			"frame":     realtime.Frame{Type: realtime.FrameTyping, Workspace: &ws},
		})
		require.NoError(t, err)
		m.relayed <- &redis.Message{Payload: string(payload)}
		assert.Equal(t, realtime.FrameTyping, readFrame(t, conn).Type)
	})
}

func TestInstance_UserUpdated(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var updated broker.MessageHandler
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeUserUpdated, mock.Anything).
		Run(func(a mock.Arguments) { updated, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Maybe()
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	require.NotNil(t, updated)
	conn := connect(t, i, m, user, ws)

	// The user's own sockets get their preferences, on every instance.
	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).
		Return([]workspaces.Workspace{workspaceMock(t, ws)}, nil).Once()
	m.redis.On("Publish", mock.Anything, prefix+":relay:"+ws.String(), mock.Anything).
		Return(redis.NewIntResult(1, nil)).Once()
	env, err := messages.NewEnvelope(broker.ChannelNormal.String(),
		messages.NewUserUpdated(user, new("Europe/Paris"), "fr_FR"), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, updated(t.Context(), nil, env))
	frame := readFrame(t, conn)
	assert.Equal(t, realtime.FrameUserUpdated, frame.Type)
	assert.JSONEq(t, `{"user":"`+user.String()+`","time_zone":"Europe/Paris","locale":"fr_FR"}`, string(frame.Data))

	// A user without workspaces has no socket to tell.
	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).Return([]workspaces.Workspace{}, nil).Once()
	env, err = messages.NewEnvelope(broker.ChannelNormal.String(), messages.NewUserUpdated(user, nil, ""),
		types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, updated(t.Context(), nil, env))
}

func TestInstance_E2EEUpdated(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var updated broker.MessageHandler
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeE2EEIdentityUpdated,
		mock.Anything).
		Run(func(a mock.Arguments) { updated, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Maybe()
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	require.NotNil(t, updated)
	conn := connect(t, i, m, user, ws)

	// The user's own sockets get the identity version, on every instance.
	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).
		Return([]workspaces.Workspace{workspaceMock(t, ws)}, nil).Once()
	m.redis.On("Publish", mock.Anything, prefix+":relay:"+ws.String(), mock.Anything).
		Return(redis.NewIntResult(1, nil)).Once()
	device := types.NewIDV7Random()
	env, err := messages.NewEnvelope(broker.ChannelNormal.String(),
		messages.NewE2EEIdentityUpdated(user, 3, messages.E2EEDeviceAdded, types.NewNullIDV7FromIDV7(&device)),
		types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, updated(t.Context(), nil, env))
	frame := readFrame(t, conn)
	assert.Equal(t, realtime.FrameE2EEUpdated, frame.Type)
	assert.JSONEq(t, `{"version":3}`, string(frame.Data))

	// A user without workspaces has no socket to tell.
	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).Return([]workspaces.Workspace{}, nil).Once()
	env, err = messages.NewEnvelope(broker.ChannelNormal.String(),
		messages.NewE2EEIdentityUpdated(user, 3, messages.E2EEBackupRemoved, types.NullIDV7{}), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, updated(t.Context(), nil, env))
}
