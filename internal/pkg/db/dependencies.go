package db

import (
	"context"
	"time"
)

// HealthSettings gives the database's health check its durations.
type HealthSettings interface {
	// DBPingTimeout is how long a ping may take.
	DBPingTimeout(ctx context.Context) time.Duration
	// DBSlowPing is the ping latency past which the database is yellow.
	DBSlowPing(ctx context.Context) time.Duration
	// DBBusyPool is the share of a pool's connections in use, from 0 to 1,
	// past which the database is yellow.
	DBBusyPool(ctx context.Context) float64
}
