package workhours

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// WorkspaceSettings reads the time zone and the restrictions.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	Customized(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	String(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (string, error)
}

// Workspaces checks the exempt members are members.
type Workspaces interface {
	ActiveMembersIn(ctx context.Context, workspace types.IDV7, users []types.IDV7, tx ...pgx.Tx) ([]types.IDV7, error)
}

// AdminLogs records the changes of working hours.
type AdminLogs interface {
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}
