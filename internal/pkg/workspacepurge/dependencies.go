package workspacepurge

import (
	"context"
	"time"

	"busypeople.tech/server/pkg/types"
)

// Files deletes the files of a workspace with the bytes behind them.
type Files interface {
	DeleteWorkspaceFiles(ctx context.Context, workspace types.IDV7) (int, error)
}

// Workspaces tells which deleted workspaces are due for the purge.
type Workspaces interface {
	PurgeBefore(ctx context.Context, now time.Time) (time.Time, error)
}
