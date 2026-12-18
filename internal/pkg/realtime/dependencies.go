package realtime

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/redis/go-redis/v9"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// Broker is the subset of the broker used by realtime.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
	Flush(ctx context.Context, ids ...types.IDV7)
	Subscribe(ctx context.Context, channel broker.Channel, key string) error
	Unsubscribe(ctx context.Context, channel broker.Channel, key string) error
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}

// Workspaces is the subset of the workspaces handler used by realtime.
type Workspaces interface {
	GetUserWorkspaces(ctx context.Context, userID types.IDV7, tx ...pgx.Tx) ([]workspaces.Workspace, error)
}

// Redis is the subset of the Redis client used by realtime (tickets and
// presence).
type Redis interface {
	Del(ctx context.Context, keys ...string) *redis.IntCmd
	Get(ctx context.Context, key string) *redis.StringCmd
	GetDel(ctx context.Context, key string) *redis.StringCmd
	HGet(ctx context.Context, key, field string) *redis.StringCmd
	HSet(ctx context.Context, key string, values ...any) *redis.IntCmd
	Publish(ctx context.Context, channel string, message any) *redis.IntCmd
	Set(ctx context.Context, key string, value any, expiration time.Duration) *redis.StatusCmd
	ZAdd(ctx context.Context, key string, members ...redis.Z) *redis.IntCmd
	ZCount(ctx context.Context, key, from, to string) *redis.IntCmd
	ZRangeByScore(ctx context.Context, key string, opt *redis.ZRangeBy) *redis.StringSliceCmd
	ZRem(ctx context.Context, key string, members ...any) *redis.IntCmd
	ZRemRangeByScore(ctx context.Context, key, minScore, maxScore string) *redis.IntCmd
	ZScore(ctx context.Context, key, member string) *redis.FloatCmd
}

// PubSub is the Redis pub/sub connection that receives the frames other
// instances relay.
type PubSub interface {
	Subscribe(ctx context.Context, channels ...string) error
	Unsubscribe(ctx context.Context, channels ...string) error
	Channel(opts ...redis.ChannelOption) <-chan *redis.Message
	Close() error
}
