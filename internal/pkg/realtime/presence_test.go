package realtime_test

import (
	"strconv"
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

const onlineKey = prefix + ":presence:online"

// expectPublish expects the presence of `user` to be published with
// `status` to one workspace, then flushed.
func expectPublish(t *testing.T, m *mocks, user, ws types.IDV7, status realtime.Status) {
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
	m.broker.On("Flush", mock.Anything, id).Return().Once()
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

	i.Sweep(t.Context())
}
