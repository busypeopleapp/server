package mfa

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// AdminLogs records the instance admins' resets of second factors.
type AdminLogs interface {
	// Create records a new admin log entry.
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Mailing tells a user that their second factors changed.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Settings reads the instance's second factor policy.
type Settings interface {
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	GetInt64(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (int64, error)
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}

// Users reads the account a mail about its second factors goes to.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Workspaces builds the address of a workspace, the origin of its
// WebAuthn ceremonies.
type Workspaces interface {
	BuildLink(ctx context.Context, workspace types.NullIDV7, relativeLink string, tx ...pgx.Tx) (string, error)
}

// WorkspaceSettings reads a workspace's second factor policy.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	Int(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (int64, error)
}
