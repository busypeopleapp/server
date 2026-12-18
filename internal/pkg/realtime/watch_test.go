package realtime_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// sync waits until the server handled the frames sent before: it answers
// them in order.
func sync(t *testing.T, conn *websocket.Conn) {
	t.Helper()
	require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FramePing}))
	assert.Equal(t, realtime.FramePong, readFrame(t, conn).Type)
}

func watch(t *testing.T, conn *websocket.Conn, frameType string, ws, chat types.IDV7) {
	t.Helper()
	require.NoError(t, conn.WriteJSON(realtime.Frame{Type: frameType, Workspace: &ws, Chat: &chat}))
}

func TestInstance_Watch(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("refused without the right to read the chat", func(t *testing.T) {
		i, m := getInstance(t)
		conn := connect(t, i, m, user, ws)
		chat := types.NewIDV7Random()

		watch(t, conn, realtime.FrameChatWatch, ws, chat)
		f := readFrame(t, conn)
		assert.Equal(t, realtime.FrameError, f.Type)
		assert.JSONEq(t, `{"code":"not_allowed"}`, string(f.Data))

		i.SetWatchChecker(func(context.Context, types.IDV7, types.IDV7, types.IDV7) error {
			return errors.New("not a reader")
		})
		watch(t, conn, realtime.FrameChatWatch, ws, chat)
		assert.JSONEq(t, `{"code":"not_allowed"}`, string(readFrame(t, conn).Data))

		watch(t, conn, realtime.FrameChatWatch, types.NewIDV7Random(), chat)
		assert.JSONEq(t, `{"code":"invalid_workspace"}`, string(readFrame(t, conn).Data))
		assert.Empty(t, i.Watchers(ws, chat))
	})

	t.Run("a watched chat's frames reach the socket until unwatched", func(t *testing.T) {
		i, m := getInstance(t)
		conn := connect(t, i, m, user, ws)
		chat := types.NewIDV7Random()
		var checked types.IDV7
		i.SetWatchChecker(func(_ context.Context, u, w, c types.IDV7) error {
			if u == user && w == ws {
				checked = c
			}
			return nil
		})

		watch(t, conn, realtime.FrameChatWatch, ws, chat)
		sync(t, conn)
		assert.Equal(t, chat, checked)
		assert.Equal(t, []types.IDV7{user}, i.Watchers(ws, chat))

		i.SendToWatchers(ws, chat, []types.IDV7{user}, realtime.Frame{Type: realtime.FrameChatEvent, Chat: &chat})
		f := readFrame(t, conn)
		assert.Equal(t, realtime.FrameChatEvent, f.Type)
		assert.Equal(t, chat, *f.Chat)

		watch(t, conn, realtime.FrameChatUnwatch, ws, chat)
		sync(t, conn)
		assert.Empty(t, i.Watchers(ws, chat))
	})

	t.Run("past the cap the oldest is dropped; unwatching by user and closing stop it", func(t *testing.T) {
		i, m := getInstance(t)
		conn := connect(t, i, m, user, ws)
		i.SetWatchChecker(func(context.Context, types.IDV7, types.IDV7, types.IDV7) error { return nil })

		chats := make([]types.IDV7, realtime.MaxWatchedChats+1)
		for n := range chats {
			chats[n] = types.NewIDV7Random()
			watch(t, conn, realtime.FrameChatWatch, ws, chats[n])
		}
		sync(t, conn)
		assert.Empty(t, i.Watchers(ws, chats[0]))
		for _, c := range chats[1:] {
			assert.Equal(t, []types.IDV7{user}, i.Watchers(ws, c))
		}

		i.Unwatch(ws, chats[1], []types.IDV7{types.NewIDV7Random()})
		assert.Equal(t, []types.IDV7{user}, i.Watchers(ws, chats[1]))
		i.Unwatch(ws, chats[1], []types.IDV7{user})
		assert.Empty(t, i.Watchers(ws, chats[1]))
		i.Unwatch(ws, chats[2], nil)
		assert.Empty(t, i.Watchers(ws, chats[2]))

		m.broker.On("Unsubscribe", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
		require.NoError(t, conn.Close())
		assert.Eventually(
			t,
			func() bool { return len(i.Watchers(ws, chats[3])) == 0 },
			2*time.Second,
			10*time.Millisecond,
		)
	})
}
