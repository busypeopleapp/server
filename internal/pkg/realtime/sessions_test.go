package realtime_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// readCloseError reads a socket until it closes, and returns its close error.
func readCloseError(t *testing.T, conn *websocket.Conn) *websocket.CloseError {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	for {
		_, _, err := conn.ReadMessage()
		if err == nil {
			continue
		}
		var closeErr *websocket.CloseError
		require.ErrorAs(t, err, &closeErr)
		return closeErr
	}
}

func TestInstance_SessionsEnded(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	ended, kept := types.NewIDV7Random(), types.NewIDV7Random()

	i, m := getInstance(t)
	var handler broker.MessageHandler
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeSessionsEnded, mock.Anything).
		Run(func(a mock.Arguments) { handler, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Maybe()
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	require.NotNil(t, handler)

	endedConn := connectSession(t, i, m, user, ws, ended, false)
	keptConn := connectSession(t, i, m, user, ws, kept, true)

	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).
		Return([]workspaces.Workspace{workspaceMock(t, ws)}, nil).Once()
	m.redis.On("Publish", mock.Anything, prefix+":relay:"+ws.String(), mock.MatchedBy(func(p []byte) bool {
		var r struct {
			End struct {
				Sessions []types.IDV7 `json:"sessions"`
				Reason   string       `json:"reason"`
			} `json:"end"`
		}
		return json.Unmarshal(p, &r) == nil && len(r.End.Sessions) == 1 && r.End.Sessions[0] == ended &&
			r.End.Reason == "ended_elsewhere"
	})).Return(redis.NewIntResult(1, nil)).Once()

	env, err := messages.NewEnvelope(broker.ChannelNormal.String(),
		messages.NewSessionsEnded(user, []types.IDV7{ended}, "ended_elsewhere"), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, handler(t.Context(), nil, env))

	// The ended session's socket closes with the reason; the other one is
	// told to read the sessions list again.
	closeErr := readCloseError(t, endedConn)
	assert.Equal(t, 4401, closeErr.Code)
	assert.Equal(t, "ended_elsewhere", closeErr.Text)
	assert.Equal(t, realtime.FrameSessionsChanged, readFrame(t, keptConn).Type)
}

func TestInstance_SessionsEnded_Relayed(t *testing.T) {
	user, ws, ended := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Maybe()
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connectSession(t, i, m, user, ws, ended, false)

	payload, err := json.Marshal(map[string]any{
		"origin":    types.NewIDV7Random(),
		"workspace": ws,
		"users":     []types.IDV7{user},
		"frame":     realtime.Frame{Type: realtime.FrameSessionsChanged},
		"end":       map[string]any{"sessions": []types.IDV7{ended}, "reason": "password_changed"},
	})
	require.NoError(t, err)
	m.relayed <- &redis.Message{Payload: string(payload)}

	closeErr := readCloseError(t, conn)
	assert.Equal(t, 4401, closeErr.Code)
	assert.Equal(t, "password_changed", closeErr.Text)
}

func TestInstance_SessionStarted(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var handler broker.MessageHandler
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeSessionStarted, mock.Anything).
		Run(func(a mock.Arguments) { handler, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Maybe()
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).
		Return([]workspaces.Workspace{workspaceMock(t, ws)}, nil).Once()
	m.redis.On("Publish", mock.Anything, prefix+":relay:"+ws.String(), mock.Anything).
		Return(redis.NewIntResult(1, nil)).Once()
	env, err := messages.NewEnvelope(broker.ChannelNormal.String(),
		messages.NewSessionStarted(user, types.NewIDV7Random()), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, handler(t.Context(), nil, env))
	assert.Equal(t, realtime.FrameSessionsChanged, readFrame(t, conn).Type)
}

func TestInstance_SessionRenamed(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	var handler broker.MessageHandler
	m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeSessionRenamed, mock.Anything).
		Run(func(a mock.Arguments) { handler, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
	m.broker.On("RegisterHandler", mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil)
	m.broker.On("UnregisterHandler", mock.Anything, mock.Anything, mock.Anything).Maybe()
	m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Maybe()
	require.NoError(t, i.Start())
	conn := connect(t, i, m, user, ws)

	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).
		Return([]workspaces.Workspace{workspaceMock(t, ws)}, nil).Once()
	m.redis.On("Publish", mock.Anything, prefix+":relay:"+ws.String(), mock.Anything).
		Return(redis.NewIntResult(1, nil)).Once()
	env, err := messages.NewEnvelope(broker.ChannelNormal.String(),
		messages.NewSessionRenamed(user, types.NewIDV7Random()), types.NullIDV7{})
	require.NoError(t, err)
	require.NoError(t, handler(t.Context(), nil, env))
	assert.Equal(t, realtime.FrameSessionsChanged, readFrame(t, conn).Type)
}
