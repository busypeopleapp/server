package realtime_test

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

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

const (
	onlineKey = prefix + ":presence:online"
	activeKey = prefix + ":presence:active"
)

// expectPublish expects the presence of `user` to be published with
// `status` to one workspace, then flushed: the call returned is the flush.
func expectPublish(t *testing.T, m *mocks, user, ws types.IDV7, status realtime.Status) *mock.Call {
	t.Helper()
	m.workspaces.On("GetUserWorkspaces", mock.Anything, user).
		Return([]workspaces.Workspace{workspaceMock(t, ws)}, nil).Once()
	id := types.NewIDV7Random()
	m.broker.On("Publish", mock.Anything, broker.ChannelChat,
		mock.MatchedBy(func(msg messages.Message) bool {
			p, ok := msg.(*messages.PresenceChanged)
			return ok && p.UserID == user && p.WorkspaceID == ws && p.Status == string(status)
		}), mock.Anything,
	).Return(id, nil).Once()
	return m.broker.On("Flush", mock.Anything, id).Return().Once()
}

func TestInstance_SetStatus(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	statusKey := prefix + ":presence:status:" + user.String()

	t.Run("away is stored and published", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("Set", mock.Anything, statusKey, "away", time.Duration(0)).
			Return(redis.NewStatusResult("OK", nil)).
			Once()
		m.redis.On("ZScore", mock.Anything, onlineKey, user.String()).
			Return(redis.NewFloatResult(float64(time.Now().Unix()), nil)).Once()
		m.redis.On("Get", mock.Anything, statusKey).Return(redis.NewStringResult("away", nil)).Once()
		expectPublish(t, m, user, ws, realtime.StatusAway)

		require.NoError(t, i.SetStatus(t.Context(), user, realtime.StatusAway))
	})

	t.Run("offline cannot be chosen", func(t *testing.T) {
		i, _ := getInstance(t)
		require.ErrorIs(t, i.SetStatus(t.Context(), user, realtime.StatusOffline), realtime.ErrInvalidStatus)
	})
}

func TestInstance_GetPresence(t *testing.T) {
	user := types.NewIDV7Random()
	i, m := getInstance(t)
	seen := time.Now().Add(-time.Hour).Unix()
	m.redis.On("ZScore", mock.Anything, onlineKey, user.String()).Return(redis.NewFloatResult(0, redis.Nil)).Once()
	m.redis.On("HGet", mock.Anything, prefix+":presence:last_seen", user.String()).
		Return(redis.NewStringResult(strconv.FormatInt(seen, 10), nil)).Once()

	list, err := i.GetPresence(t.Context(), []types.IDV7{user})
	require.NoError(t, err)
	require.Len(t, list, 1)
	assert.Equal(t, realtime.StatusOffline, list[0].Status)
	assert.Equal(t, seen, list[0].LastSeen.Unix())
}

func TestInstance_Sweep(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	i, m := getInstance(t)
	score := float64(time.Now().Add(-2 * time.Minute).Unix())

	m.redis.On("ZRangeByScore", mock.Anything, onlineKey, mock.Anything).
		Return(redis.NewStringSliceResult([]string{user.String()}, nil)).Once()
	m.redis.On("ZScore", mock.Anything, onlineKey, user.String()).Return(redis.NewFloatResult(score, nil)).Once()
	m.redis.On("ZRem", mock.Anything, onlineKey, user.String()).Return(redis.NewIntResult(1, nil)).Once()
	m.redis.On("HSet", mock.Anything, prefix+":presence:last_seen", user.String(), mock.Anything).
		Return(redis.NewIntResult(1, nil)).Once()
	// Publishing reads the presence again: now offline.
	m.redis.On("ZScore", mock.Anything, onlineKey, user.String()).Return(redis.NewFloatResult(0, redis.Nil)).Once()
	m.redis.On("HGet", mock.Anything, prefix+":presence:last_seen", user.String()).
		Return(redis.NewStringResult(strconv.FormatInt(int64(score), 10), nil)).Once()
	expectPublish(t, m, user, ws, realtime.StatusOffline)
	m.redis.On("ZRangeByScore", mock.Anything, activeKey, mock.Anything).
		Return(redis.NewStringSliceResult(nil, nil)).Once()

	i.Sweep(t.Context())
}

func TestInstance_AutoAway(t *testing.T) {
	user, ws := types.NewIDV7Random(), types.NewIDV7Random()
	statusKey := prefix + ":presence:status:" + user.String()
	now := redis.NewFloatResult(float64(time.Now().Unix()), nil)
	stale := redis.NewFloatResult(float64(time.Now().Add(-2*time.Minute).Unix()), nil)
	none := redis.NewStringResult("", redis.Nil)

	t.Run("connected with an active socket: online", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("ZScore", mock.Anything, onlineKey, user.String()).Return(now).Once()
		m.redis.On("Get", mock.Anything, statusKey).Return(none).Once()
		m.redis.On("ZScore", mock.Anything, activeKey, user.String()).Return(now).Once()

		list, err := i.GetPresence(t.Context(), []types.IDV7{user})
		require.NoError(t, err)
		assert.Equal(t, realtime.StatusOnline, list[0].Status)
		assert.False(t, list[0].Auto)
	})

	t.Run("connected, every socket idle: away on their own", func(t *testing.T) {
		for name, active := range map[string]*redis.FloatCmd{
			"stale":     stale,
			"forgotten": redis.NewFloatResult(0, redis.Nil),
		} {
			t.Run(name, func(t *testing.T) {
				i, m := getInstance(t)
				m.redis.On("ZScore", mock.Anything, onlineKey, user.String()).Return(now).Once()
				m.redis.On("Get", mock.Anything, statusKey).Return(none).Once()
				m.redis.On("ZScore", mock.Anything, activeKey, user.String()).Return(active).Once()

				list, err := i.GetPresence(t.Context(), []types.IDV7{user})
				require.NoError(t, err)
				assert.Equal(t, realtime.StatusAway, list[0].Status)
				assert.True(t, list[0].Auto)
			})
		}
	})

	t.Run("a status chosen wins", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("ZScore", mock.Anything, onlineKey, user.String()).Return(now).Once()
		m.redis.On("Get", mock.Anything, statusKey).Return(redis.NewStringResult("dnd", nil)).Once()

		list, err := i.GetPresence(t.Context(), []types.IDV7{user})
		require.NoError(t, err)
		assert.Equal(t, realtime.StatusDND, list[0].Status)
		assert.False(t, list[0].Auto)
	})

	t.Run("the sweep publishes away those still connected, idle", func(t *testing.T) {
		i, m := getInstance(t)
		dnd, gone := types.NewIDV7Random(), types.NewIDV7Random()
		m.redis.On("ZRangeByScore", mock.Anything, onlineKey, mock.Anything).
			Return(redis.NewStringSliceResult(nil, nil)).Once()
		m.redis.On("ZRangeByScore", mock.Anything, activeKey, mock.Anything).
			Return(redis.NewStringSliceResult([]string{user.String(), dnd.String(), gone.String()}, nil)).Once()
		for _, u := range []types.IDV7{user, dnd, gone} {
			m.redis.On("ZRem", mock.Anything, activeKey, u.String()).Return(redis.NewIntResult(1, nil)).Once()
		}
		// Idle: away.
		m.redis.On("ZScore", mock.Anything, onlineKey, user.String()).Return(now).Once()
		m.redis.On("Get", mock.Anything, statusKey).Return(none).Once()
		m.redis.On("ZScore", mock.Anything, activeKey, user.String()).Return(redis.NewFloatResult(0, redis.Nil)).Once()
		expectPublish(t, m, user, ws, realtime.StatusAway)
		// Chose do not disturb: nothing changes.
		m.redis.On("ZScore", mock.Anything, onlineKey, dnd.String()).Return(now).Once()
		m.redis.On("Get", mock.Anything, prefix+":presence:status:"+dnd.String()).
			Return(redis.NewStringResult("dnd", nil)).Once()
		// Gone: published offline by the other sweep.
		m.redis.On("ZScore", mock.Anything, onlineKey, gone.String()).Return(redis.NewFloatResult(0, redis.Nil)).Once()
		m.redis.On("HGet", mock.Anything, prefix+":presence:last_seen", gone.String()).Return(none).Once()

		i.Sweep(t.Context())
	})

	t.Run("an idle socket keeps the user online but not active", func(t *testing.T) {
		i, m := getInstance(t)
		var online, active atomic.Int32
		var back atomic.Bool // the next activity brings the user back from away
		m.redis.On("ZAdd", mock.Anything, onlineKey, mock.Anything).
			Return(func(context.Context, string, ...redis.Z) *redis.IntCmd {
				online.Add(1)
				return redis.NewIntResult(0, nil)
			}).Maybe()
		m.redis.On("ZAdd", mock.Anything, activeKey, mock.Anything).
			Return(func(context.Context, string, ...redis.Z) *redis.IntCmd {
				active.Add(1)
				if back.Swap(false) {
					return redis.NewIntResult(1, nil)
				}
				return redis.NewIntResult(0, nil)
			}).Maybe()
		conn := connect(t, i, m, user, ws)
		require.Eventually(t, func() bool { return active.Load() == 1 }, time.Second, 5*time.Millisecond)

		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FrameIdle}))
		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FrameHeartbeat}))
		require.Eventually(t, func() bool { return online.Load() == 2 }, time.Second, 5*time.Millisecond)
		assert.Equal(t, int32(1), active.Load())

		// Back: away on their own until now, the user is published online.
		back.Store(true)
		m.redis.On("ZScore", mock.Anything, onlineKey, user.String()).Return(now).Once()
		m.redis.On("Get", mock.Anything, statusKey).Return(none).Once()
		m.redis.On("ZScore", mock.Anything, activeKey, user.String()).Return(now).Once()
		flushed := make(chan struct{})
		expectPublish(t, m, user, ws, realtime.StatusOnline).Run(func(mock.Arguments) { close(flushed) })
		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FrameActive}))
		select {
		case <-flushed:
		case <-time.After(time.Second):
			t.Fatal("not published online")
		}

		require.NoError(t, conn.WriteJSON(realtime.Frame{Type: realtime.FrameHeartbeat}))
		require.Eventually(t, func() bool { return active.Load() == 3 }, time.Second, 5*time.Millisecond)
	})
}
