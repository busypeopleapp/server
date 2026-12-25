package realtime_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"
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

// connect serves one socket of `user`, member of `ws`, and returns the
// client side once the server registered it.
func connect(t *testing.T, i *realtime.Instance, m *mocks, user, ws types.IDV7) *websocket.Conn {
	t.Helper()
	return connectSession(t, i, m, user, ws, types.NewIDV7Random(), false)
}

// connectSession is [connect] for a given session; with subscribed, the
// instance already listens to the workspace (another socket of it).
func connectSession(
	t *testing.T,
	i *realtime.Instance,
	m *mocks,
	user, ws, session types.IDV7,
	subscribed bool,
) *websocket.Conn {
	t.Helper()
	expectSocket(t, m, user, ws, subscribed)
	return serveSocket(t, i, user, session)
}

// expectSocket expects what serving a socket of `user`, member of `ws`,
// calls.
func expectSocket(t *testing.T, m *mocks, user, ws types.IDV7, subscribed bool) {
	t.Helper()
	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).
		Return([]workspaces.Workspace{workspaceMock(t, ws)}, nil).Once()
	if !subscribed {
		expectSubscribe(m, ws)
	}
	// Already online: no presence change to publish.
	m.redis.On("ZAdd", mock.Anything, onlineKey, mock.Anything).Return(redis.NewIntResult(0, nil)).Maybe()
	m.redis.On("ZAdd", mock.Anything, activeKey, mock.Anything).Return(redis.NewIntResult(0, nil)).Maybe()
}

// expectSubscribe expects the subscriptions of an instance to a
// workspace's channels.
func expectSubscribe(m *mocks, ws types.IDV7) {
	m.broker.On("Subscribe", mock.Anything, broker.ChannelChat, ws.String()).Return(nil).Once()
	m.broker.On("Subscribe", mock.Anything, broker.ChannelProjects, ws.String()).Return(nil).Once()
	m.broker.On("Subscribe", mock.Anything, broker.ChannelCalendars, ws.String()).Return(nil).Once()
	m.broker.On("Subscribe", mock.Anything, broker.ChannelDocuments, ws.String()).Return(nil).Once()
	m.broker.On("Subscribe", mock.Anything, broker.ChannelNotifications, ws.String()).Return(nil).Once()
}

// serveSocket serves one socket of a user's session, and returns the
// client side once the server registered it.
func serveSocket(t *testing.T, i *realtime.Instance, user, session types.IDV7) *websocket.Conn {
	t.Helper()
	conn := dialSocket(t, i, user, session, nil)
	require.Equal(t, realtime.FrameReady, readFrame(t, conn).Type)

	// The read loop starts after registration: a pong proves it.
	require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FramePing}))
	assert.Equal(t, realtime.FramePong, readFrame(t, conn).Type)
	return conn
}

// dialSocket serves one socket of a user's session, catching up from
// `last` when given, and returns the client side.
func dialSocket(t *testing.T, i *realtime.Instance, user, session types.IDV7, last *types.IDV7) *websocket.Conn {
	t.Helper()
	upgrader := websocket.Upgrader{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if !assert.NoError(t, err) {
			return
		}
		assert.NoError(t, i.Serve(context.Background(), conn, user, session, last))
	}))
	t.Cleanup(srv.Close)

	conn, resp, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(srv.URL, "http"), nil)
	require.NoError(t, err)
	_ = resp.Body.Close()
	t.Cleanup(func() { _ = conn.Close() })
	return conn
}

func readFrame(t *testing.T, conn *websocket.Conn) realtime.Frame {
	t.Helper()
	require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
	var f realtime.Frame
	require.NoError(t, conn.ReadJSON(&f))
	return f
}

func TestInstance_Serve(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("delivers workspace frames to the socket", func(t *testing.T) {
		i, m := getInstance(t)
		opened := testhelpers.WatchMetric(t, "bp_realtime_sockets_opened_total")
		conn := connect(t, i, m, user, ws)
		opened(1)

		sent := testhelpers.WatchMetric(t, "bp_realtime_frames_sent_total", "type", realtime.FrameProjectEvent)
		i.SendToWorkspace(ws, realtime.Frame{Type: realtime.FrameProjectEvent, Workspace: &ws})
		sent(1)
		f := readFrame(t, conn)
		assert.Equal(t, realtime.FrameProjectEvent, f.Type)
		assert.Equal(t, ws, *f.Workspace)

		i.SendToUsers(ws, []types.IDV7{user}, realtime.Frame{Type: realtime.FrameChatEvent})
		assert.Equal(t, realtime.FrameChatEvent, readFrame(t, conn).Type)
	})

	t.Run("stopping closes the sockets with 1001", func(t *testing.T) {
		i, m := getInstance(t)
		conn := connect(t, i, m, user, ws)
		i.Stop()
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
		_, _, err := conn.ReadMessage()
		require.True(t, websocket.IsCloseError(err, websocket.CloseGoingAway), "%v", err)
	})

	t.Run("an unknown frame gets an error frame", func(t *testing.T) {
		i, m := getInstance(t)
		conn := connect(t, i, m, user, ws)

		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: "nope"}))
		f := readFrame(t, conn)
		assert.Equal(t, realtime.FrameError, f.Type)
		assert.JSONEq(t, `{"code":"unknown_type"}`, string(f.Data))
	})

	t.Run("a removed user's sockets close with 4403", func(t *testing.T) {
		i, m := getInstance(t)
		conn := connect(t, i, m, user, ws)

		closed := testhelpers.WatchMetric(t, "bp_realtime_sockets_closed_total", "reason", "removed")
		i.DisconnectUser(user, 4403, "removed from a workspace")
		closed(1)
		require.NoError(t, conn.SetReadDeadline(time.Now().Add(2*time.Second)))
		_, _, err := conn.ReadMessage()
		var closeErr *websocket.CloseError
		require.ErrorAs(t, err, &closeErr)
		assert.Equal(t, 4403, closeErr.Code)
	})
}

func TestInstance_Handlers(t *testing.T) {
	t.Run("a member removal is fanned out to the workspace's instances", func(t *testing.T) {
		i, m := getInstance(t)
		ws, user := types.NewIDV7Random(), types.NewIDV7Random()

		var removed, presence, disconnect, projectEvent func(context.Context, pgx.Tx, *messages.Envelope) error
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypePresenceChanged, mock.Anything).
			Run(func(a mock.Arguments) { presence, _ = a.Get(3).(broker.MessageHandler) }).Return(nil).Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeRealtimeDisconnect, mock.Anything).
			Run(func(a mock.Arguments) { disconnect, _ = a.Get(3).(broker.MessageHandler) }).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelProjects, messages.TypeProjectEvent, mock.Anything).
			Run(func(a mock.Arguments) { projectEvent, _ = a.Get(3).(broker.MessageHandler) }).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelProjects, messages.TypeProjectGroupEvent,
			mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelProjects, messages.TypeProjectsAccessChanged,
			mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelProjects, messages.TypeProjectsFavoritesChanged,
			mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelCalendars, messages.TypeCalendarEvent, mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelDocuments, messages.TypeDocumentEvent, mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNotifications, messages.TypeNotificationCreated,
			mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNotifications, messages.TypeNotificationsRead,
			mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeUserUpdated, mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeE2EEIdentityUpdated,
			mock.Anything).
			Return(nil).
			Once()
		var memberUpdated broker.MessageHandler
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeWorkspaceMemberUpdated,
			mock.Anything).
			Run(func(a mock.Arguments) { memberUpdated, _ = a.Get(3).(broker.MessageHandler) }).
			Return(nil).
			Once()
		var stateChanged broker.MessageHandler
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeWorkspaceStateChanged,
			mock.Anything).
			Run(func(a mock.Arguments) { stateChanged, _ = a.Get(3).(broker.MessageHandler) }).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeWorkspaceMemberErased,
			mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeWorkspaceEmojiChanged,
			mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeIntegrationChanged,
			mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelChat, messages.TypeIntegrationEventStored,
			mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeWorkspaceRemovedMember, mock.Anything).
			Run(func(a mock.Arguments) { removed, _ = a.Get(3).(broker.MessageHandler) }).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeSessionStarted, mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeSessionRenamed, mock.Anything).
			Return(nil).
			Once()
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeSessionsEnded, mock.Anything).
			Return(nil).
			Once()
		var deleted broker.MessageHandler
		m.broker.On("RegisterHandler", mock.Anything, broker.ChannelNormal, messages.TypeWorkspaceDeleted, mock.Anything).
			Run(func(a mock.Arguments) { deleted, _ = a.Get(3).(broker.MessageHandler) }).
			Return(nil).
			Once()
		m.redis.On("ZRangeByScore", mock.Anything, mock.Anything, mock.Anything).
			Return(redis.NewStringSliceResult(nil, nil)).Maybe()
		require.NoError(t, i.Start())
		require.NotNil(t, presence)
		require.NotNil(t, disconnect)
		require.NotNil(t, projectEvent)

		m.broker.On("Publish", mock.Anything, broker.ChannelChat,
			mock.MatchedBy(func(msg messages.Message) bool {
				d, ok := msg.(*messages.RealtimeDisconnect)
				return ok && d.UserID == user && d.WorkspaceID == ws
			}), mock.Anything, mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()

		env, err := messages.NewEnvelope(broker.ChannelNormal.String(),
			messages.NewWorkspaceRemovedMember(ws, user), types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, removed(t.Context(), nil, env))

		// A deleted workspace closes every socket of its members.
		m.broker.On("Publish", mock.Anything, broker.ChannelChat,
			mock.MatchedBy(func(msg messages.Message) bool {
				d, ok := msg.(*messages.RealtimeDisconnect)
				return ok && d.WholeWorkspace && d.WorkspaceID == ws
			}), mock.Anything, mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		env, err = messages.NewEnvelope(broker.ChannelNormal.String(),
			messages.NewWorkspaceDeleted(ws), types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, deleted(t.Context(), nil, env))

		// Presence and disconnect frames for a workspace without local
		// sockets are no-ops.
		lastSeen := time.Now()
		env, err = messages.NewEnvelope(broker.ChannelChat.String(),
			messages.NewPresenceChanged(ws, user, "online", &lastSeen, false), types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, presence(t.Context(), nil, env))
		env, err = messages.NewEnvelope(broker.ChannelChat.String(),
			messages.NewRealtimeDisconnect(ws, user), types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, disconnect(t.Context(), nil, env))
		env, err = messages.NewEnvelope(broker.ChannelChat.String(),
			messages.NewRealtimeDisconnectWorkspace(ws), types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, disconnect(t.Context(), nil, env))
		env, err = messages.NewEnvelope(broker.ChannelChat.String(),
			&messages.WorkspaceMemberUpdated{WorkspaceID: ws, UserID: user, Position: new("Designer"),
				Picture: &messages.MemberPicture{ID: types.NewIDV7Random(), Color: "#336699"}},
			types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, memberUpdated(t.Context(), nil, env))
		env, err = messages.NewEnvelope(broker.ChannelChat.String(),
			&messages.WorkspaceStateChanged{WorkspaceID: ws, State: "read_only"}, types.NullIDV7{})
		require.NoError(t, err)
		require.NoError(t, stateChanged(t.Context(), nil, env))
	})
}
