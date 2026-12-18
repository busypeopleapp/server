package storage

import (
	"context"
	"time"
)

// HealthSettings gives the storages' health check its durations.
type HealthSettings interface {
	// StorageCacheTTL is how long the storages' health is served again.
	StorageCacheTTL(ctx context.Context) time.Duration
}
