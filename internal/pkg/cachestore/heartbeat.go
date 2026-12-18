package cachestore

import (
	"context"
	"time"

	redis "github.com/redis/go-redis/v9"
	"go.uber.org/zap"
)

// SetHeartbeat the heartbeat timer.
func (s *Store) SetHeartbeat(interval time.Duration) {
	if interval == 0 {
		return
	}
	s.heartbeatTicker = time.NewTicker(interval)

	check := func(c redis.Cmdable) {
		if c == nil {
			s.SetOnline(false)
			return
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()

		err := c.Ping(ctx).Err()
		if err != nil {
			if s.IsOnline() {
				s.logger.With(zap.Error(err)).Warn("Lost connection to redis")
				s.SetOnline(false)
			}
		} else if !s.IsOnline() {
			s.logger.Info("Redis server is (back) online")
			s.SetOnline(true)
		}
	}

	check(s.Client)
	go func(ticker *time.Ticker) {
		for {
			select {
			case <-ticker.C:
				check(s.Client)
			case <-s.stop:
				return
			}
		}
	}(s.heartbeatTicker)
}
