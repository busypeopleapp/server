package realtime

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/metrics"
	"busypeople.tech/server/pkg/types"
)

// Status is a user's presence status.
type Status string

// Presence statuses. Online and offline follow the user's sockets; away
// and dnd are set by the user and shown while they are connected.
const (
	StatusOnline  Status = "online"
	StatusAway    Status = "away"
	StatusDND     Status = "dnd"
	StatusOffline Status = "offline"
)

// PresenceTTL is how long a user stays online without a heartbeat or a
// pong from any of their sockets.
const PresenceTTL = 60 * time.Second

// SweepPeriod is how often expired presences are turned offline.
const SweepPeriod = 20 * time.Second

// ErrInvalidStatus is returned when setting a status a user cannot choose.
var ErrInvalidStatus = errors.New("invalid presence status")

// Presence is a user's presence.
type Presence struct {
	User     types.IDV7
	Status   Status
	LastSeen *time.Time
}

// SetStatus sets the status a user chose: online (no manual status), away
// or dnd. It is published to the user's workspaces.
func (i *Instance) SetStatus(ctx context.Context, user types.IDV7, status Status) error {
	if i.disabled {
		return ErrDisabled
	}
	var err error
	switch status {
	case StatusOnline:
		err = i.redis.Del(ctx, i.statusKey(user)).Err()
	case StatusAway, StatusDND:
		err = i.redis.Set(ctx, i.statusKey(user), string(status), 0).Err()
	case StatusOffline:
		// Offline follows the sockets; it cannot be chosen.
		return ErrInvalidStatus
	default:
		return ErrInvalidStatus
	}
	if err != nil {
		return fmt.Errorf("failed to store presence status: %w", err)
	}
	i.publishPresence(ctx, user)
	return nil
}

// GetPresence returns the presence of some users.
func (i *Instance) GetPresence(ctx context.Context, users []types.IDV7) ([]Presence, error) {
	out := make([]Presence, 0, len(users))
	for _, u := range users {
		p, err := i.presenceOf(ctx, u)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}

// touchPresence records that a user is connected now; a user that was
// offline is published online.
func (i *Instance) touchPresence(ctx context.Context, user types.IDV7) {
	added, err := i.redis.ZAdd(ctx, i.key("presence", "online"), redis.Z{
		Score:  float64(time.Now().Unix()),
		Member: user.String(),
	}).Result()
	if err != nil {
		i.logger.Warn("failed to record presence", zap.Error(err))
		return
	}
	if added > 0 {
		i.publishPresence(ctx, user)
	}
}

// presenceOf reads a user's effective presence.
func (i *Instance) presenceOf(ctx context.Context, user types.IDV7) (Presence, error) {
	p := Presence{User: user, Status: StatusOffline}
	if i.disabled {
		return p, nil
	}
	score, err := i.redis.ZScore(ctx, i.key("presence", "online"), user.String()).Result()
	if err != nil && !errors.Is(err, redis.Nil) {
		return p, fmt.Errorf("failed to read presence: %w", err)
	}
	if err == nil && time.Since(time.Unix(int64(score), 0)) <= PresenceTTL {
		seen := time.Unix(int64(score), 0)
		p.LastSeen = &seen
		p.Status = StatusOnline
		manual, errStatus := i.redis.Get(ctx, i.statusKey(user)).Result()
		if errStatus == nil {
			p.Status = Status(manual)
		} else if !errors.Is(errStatus, redis.Nil) {
			return p, fmt.Errorf("failed to read presence status: %w", errStatus)
		}
		return p, nil
	}
	last, errLast := i.redis.HGet(ctx, i.key("presence", "last_seen"), user.String()).Result()
	if errLast == nil {
		if ts, errParse := strconv.ParseInt(last, 10, 64); errParse == nil {
			seen := time.Unix(ts, 0)
			p.LastSeen = &seen
		}
	}
	return p, nil
}

// publishPresence publishes a user's presence to each of their
// workspaces, right away.
func (i *Instance) publishPresence(ctx context.Context, user types.IDV7) {
	p, err := i.presenceOf(ctx, user)
	if err != nil {
		i.logger.Warn("failed to read presence to publish", zap.Error(err))
		return
	}
	list, err := i.workspaces.GetUserWorkspaces(ctx, user)
	if err != nil {
		i.logger.Warn("failed to load workspaces to publish presence", zap.Error(err))
		return
	}
	ids := make([]types.IDV7, 0, len(list))
	for _, w := range list {
		id, errPublish := i.broker.Publish(ctx, broker.ChannelChat,
			messages.NewPresenceChanged(w.ID(), user, string(p.Status), p.LastSeen),
			broker.WithRoutingKey(w.ID().String()))
		if errPublish != nil {
			i.logger.Warn("failed to publish presence", zap.Error(errPublish))
			continue
		}
		ids = append(ids, id)
	}
	i.broker.Flush(ctx, ids...)
}

// Sweep turns offline the users whose presence expired. Removing a user
// from the online set is atomic, so concurrent sweeps on several
// instances publish each change once.
func (i *Instance) Sweep(ctx context.Context) {
	if i.disabled {
		return
	}
	limit := time.Now().Add(-PresenceTTL).Unix()
	expired, err := i.redis.ZRangeByScore(ctx, i.key("presence", "online"), &redis.ZRangeBy{
		Min: "-inf",
		Max: strconv.FormatInt(limit, 10),
	}).Result()
	if err != nil {
		i.logger.Warn("failed to list expired presences", zap.Error(err))
		return
	}
	for _, member := range expired {
		user, errID := types.NewIDV7(member)
		score, errScore := i.redis.ZScore(ctx, i.key("presence", "online"), member).Result()
		removed, errRem := i.redis.ZRem(ctx, i.key("presence", "online"), member).Result()
		if errID != nil || errRem != nil || removed == 0 {
			continue
		}
		if errScore == nil {
			_ = i.redis.HSet(ctx, i.key("presence", "last_seen"), member, strconv.FormatInt(int64(score), 10)).Err()
		}
		i.publishPresence(ctx, user)
	}
}

func (i *Instance) runSweeper() {
	t := time.NewTicker(SweepPeriod)
	defer t.Stop()
	for {
		select {
		case <-t.C:
			i.Sweep(i.runningCtx)
		case <-i.runningCtx.Done():
			return
		}
	}
}

func (i *Instance) statusKey(user types.IDV7) string {
	return i.key("presence", "status", user.String())
}

// startMetrics sets how the presence gauge is read: the users online on
// every instance, counted in Redis.
func (i *Instance) startMetrics() {
	if i.disabled {
		return
	}
	online := metrics.NewCache("the online users", i.logger, func(ctx context.Context) (int64, error) {
		return i.redis.ZCount(ctx, i.key("presence", "online"),
			strconv.FormatInt(time.Now().Add(-PresenceTTL).Unix(), 10), "+inf").Result()
	})
	PresenceOnline.Use(func() float64 { return float64(online.Get()) })
}
