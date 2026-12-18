package cachestore

import (
	"context"
	"time"

	"busypeople.tech/server/internal/pkg/health"
)

// CheckHealth pings the cache. The cache is not essential (the server works
// without it, slower), so it is yellow at worst: when it does not answer,
// or answers slower than slowPing. It is green when it is disabled.
func (s *Store) CheckHealth(ctx context.Context, slowPing time.Duration) health.Result {
	if s.Client == nil {
		if !s.config.Enabled {
			return health.Green(map[string]any{"enabled": false})
		}
		return health.Yellow("the cache is not connected", nil)
	}

	start := time.Now()
	err := s.Client.Ping(ctx).Err()
	latency := time.Since(start)
	details := map[string]any{"latency_ms": latency.Milliseconds()}

	switch {
	case err != nil:
		details["error"] = err.Error()
		return health.Yellow("the cache is offline", details)
	case latency >= slowPing:
		return health.Yellow("the cache is slow to answer", details)
	default:
		return health.Green(details)
	}
}

// newHealthCheck registers the cache's health check.
func newHealthCheck(s *Store, settings HealthSettings) health.Check {
	return health.Check{Name: "cachestore", Func: func(ctx context.Context) health.Result {
		return s.CheckHealth(ctx, settings.CacheSlowPing(ctx))
	}}
}
