package realtime_test

import (
	"testing"

	"github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/pkg/types"
)

func Test_Instance_Rooms(t *testing.T) {
	const roomKey = prefix + ":room:document:1"
	user := types.NewIDV7Random()

	t.Run("joining adds the user, scored now", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("ZAdd", mock.Anything, roomKey, mock.MatchedBy(func(z redis.Z) bool {
			return z.Member == user.String() && z.Score > 0
		})).Return(redis.NewIntResult(1, nil)).Once()
		require.NoError(t, i.JoinRoom(t.Context(), "document:1", user))
	})

	t.Run("members are those seen lately, the others dropped", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("ZRemRangeByScore", mock.Anything, roomKey, "-inf", mock.AnythingOfType("string")).
			Return(redis.NewIntResult(1, nil)).Once()
		m.redis.On("ZRangeByScore", mock.Anything, roomKey, mock.Anything).
			Return(redis.NewStringSliceResult([]string{user.String(), "not-an-id"}, nil)).Once()
		members, err := i.RoomMembers(t.Context(), "document:1")
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{user}, members)
	})

	t.Run("leaving removes the user", func(t *testing.T) {
		i, m := getInstance(t)
		m.redis.On("ZRem", mock.Anything, roomKey, user.String()).Return(redis.NewIntResult(1, nil)).Once()
		require.NoError(t, i.LeaveRoom(t.Context(), "document:1", user))
	})
}
