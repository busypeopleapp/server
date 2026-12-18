package cachestore

import (
	"context"
	"time"

	"github.com/gosimple/slug"
	redis "github.com/redis/go-redis/v9"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/pkg/config"
)

// Module is the fx module for the cachestore.
var Module = fx.Module("cachestore",
	fx.Provide(newConfig),
	fx.Provide(newWithHooks),
	fx.Provide(newStorer),
	health.Register(newHealthCheck),
)

// New initializes a redis cache store. The redis client is connected on
// application start, see registerHooks.
func New(cfg Config, logger *zap.Logger) *Store {
	s := NewStore(
		nil,
		"",
		logger.With(zap.String("component", "cachestore")),
	)
	s.config = cfg

	return s
}

// registerHooks connects the store to redis and starts its heartbeat on
// application start, and tears both down on stop.
func registerHooks(lc fx.Lifecycle, s *Store) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			if !s.config.Enabled {
				return nil
			}

			if s.config.Prefix != "" {
				s.prefixKey = slug.Make(s.config.Prefix)
			}

			s.Client = redis.NewClient(&redis.Options{
				Addr: s.config.Address,
				DB:   s.config.DB,
			})

			s.logger.With(zap.Uint64("interval", uint64(s.config.HeartBeatInterval))).
				Info("starting cachestore heartbeat")
			s.SetHeartbeat(time.Duration(s.config.HeartBeatInterval) * time.Second)
			return nil
		},
		OnStop: func(_ context.Context) error {
			if s.heartbeatTicker != nil {
				s.logger.Info("stopping cachestore heartbeat")
				s.heartbeatTicker.Stop()
				s.heartbeatTicker = nil
			}
			s.SetOnline(false)
			s.stop <- true
			return nil
		},
	})
}

// newWithHooks builds the *Store and registers its lifecycle hooks right away.
// fx runs OnStart hooks in registration order and builds a dependency before its
// dependents, so redis is connected before any dependent's OnStart.
func newWithHooks(lc fx.Lifecycle, cfg Config, logger *zap.Logger) *Store {
	s := New(cfg, logger)
	registerHooks(lc, s)
	return s
}

// newConfig parses the cache configuration from the environment.
func newConfig() (Config, error) {
	return config.Parse[Config]("REDIS")
}

// newStorer exposes the concrete *Store under the Storer interface consumers depend on.
func newStorer(s *Store) Storer {
	return s
}
