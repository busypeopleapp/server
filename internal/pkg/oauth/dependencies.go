package oauth

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Fetcher reads a client's metadata document, and its logo or the home
// page naming its favicon, from their URLs.
type Fetcher interface {
	Fetch(ctx context.Context, url string) ([]byte, error)
	FetchAsset(ctx context.Context, url string) (Asset, error)
}

// Plans is the subset of the plans handler used by the oauth module.
type Plans interface {
	Entitlements(ctx context.Context, workspace types.IDV7) (plans.Entitlements, error)
}

// Settings is the subset of the settings handler used by the oauth module.
type Settings interface {
	GetDuration(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (time.Duration, error)
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
}

// Users is the subset of the users handler used by the oauth module.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Workspaces is the subset of the workspaces handler used by the oauth
// module.
type Workspaces interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	BuildLink(ctx context.Context, workspace types.NullIDV7, relativeLink string, tx ...pgx.Tx) (string, error)
}

// WorkspaceSettings is the subset of the workspace settings handler used by
// the oauth module.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
}
