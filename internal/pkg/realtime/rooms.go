package realtime

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"

	"busypeople.tech/server/pkg/types"
)

// RoomTTL is how long a user stays in a room after joining or their last
// heartbeat.
const RoomTTL = 45 * time.Second

// JoinRoom puts a user in a room (or keeps them there) for [RoomTTL], on
// every instance: rooms are who has something open, such as a document,
// for relaying frames to them. Nothing without the cache store.
func (i *Instance) JoinRoom(ctx context.Context, room string, user types.IDV7) error {
	if i.disabled {
		return nil
	}
	if err := i.redis.ZAdd(ctx, i.key("room", room), redis.Z{
		Score: float64(time.Now().Unix()), Member: user.String(),
	}).Err(); err != nil {
		return fmt.Errorf("failed to join a room: %w", err)
	}
	return nil
}

// LeaveRoom takes a user out of a room.
func (i *Instance) LeaveRoom(ctx context.Context, room string, user types.IDV7) error {
	if i.disabled {
		return nil
	}
	if err := i.redis.ZRem(ctx, i.key("room", room), user.String()).Err(); err != nil {
		return fmt.Errorf("failed to leave a room: %w", err)
	}
	return nil
}

// RoomMembers returns the users in a room; dropping those whose time is
// up. None without the cache store.
func (i *Instance) RoomMembers(ctx context.Context, room string) ([]types.IDV7, error) {
	if i.disabled {
		return nil, nil
	}
	key := i.key("room", room)
	since := strconv.FormatInt(time.Now().Add(-RoomTTL).Unix(), 10)
	if err := i.redis.ZRemRangeByScore(ctx, key, "-inf", "("+since).Err(); err != nil {
		return nil, fmt.Errorf("failed to clean a room: %w", err)
	}
	members, err := i.redis.ZRangeByScore(ctx, key, &redis.ZRangeBy{Min: since, Max: "+inf"}).Result()
	if err != nil {
		return nil, fmt.Errorf("failed to read a room: %w", err)
	}
	users := make([]types.IDV7, 0, len(members))
	for _, m := range members {
		if id, errID := types.NewIDV7(m); errID == nil {
			users = append(users, id)
		}
	}
	return users, nil
}
