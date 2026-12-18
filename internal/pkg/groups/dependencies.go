package groups

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/pkg/types"
)

// Workspaces checks group members are active members of the workspace.
type Workspaces interface {
	ActiveMembersIn(ctx context.Context, workspace types.IDV7, users []types.IDV7, tx ...pgx.Tx) ([]types.IDV7, error)
}

// AdminLogs records the changes of groups.
type AdminLogs interface {
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}
