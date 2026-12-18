package cachestore

import (
	"context"
	"time"
)

// HealthSettings gives the cache's health check its durations.
type HealthSettings interface {
	// CacheSlowPing is the ping latency past which the cache is yellow.
	CacheSlowPing(ctx context.Context) time.Duration
}
