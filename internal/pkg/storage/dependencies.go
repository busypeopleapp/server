package storage

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// HealthSettings gives the storages' health check its durations.
type HealthSettings interface {
	// StorageCacheTTL is how long the storages' health is served again.
	StorageCacheTTL(ctx context.Context) time.Duration
}

// Workspaces is the subset of the workspaces handler used by the storage module.
type Workspaces interface {
	// AssignDefaultStorage gives the default storage to the workspaces
	// waiting for one; the function returned is called once committed.
	AssignDefaultStorage(ctx context.Context, tx pgx.Tx) (func(context.Context), error)
}
