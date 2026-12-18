package files

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// IntegrationEvents publishes the changes integrations may hear about.
type IntegrationEvents interface {
	Publish(ctx context.Context, tx pgx.Tx, c integrationevents.Change) error
}

// Plans is the subset of the plans handler used by the files module.
type Plans interface {
	// Get retrieves a quota by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*plans.Plan, error)
}

// Settings is the subset of the settings handler used by the files module.
type Settings interface {
	// GetBool retrieves a boolean setting.
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	// GetInt64 retrieves an int64 setting.
	GetInt64(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (int64, error)
	// GetDuration retrieves a duration setting.
	GetDuration(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (time.Duration, error)
	// GetString retrieves a string setting.
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
	// Set changes a setting.
	Set(ctx context.Context, category, key settings.Key, value any) error
}

// Storage is the subset of the storage handler used by the files module.
type Storage interface {
	// DefaultDriver returns the instance-default storage and its driver.
	DefaultDriver(ctx context.Context) (types.IDV7, storer.Driver, error)
	// Driver returns the live driver for the given storage identifier.
	Driver(id types.IDV7) (storer.Driver, error)
}

// Workspaces is the subset of the workspaces handler used by the files module.
type Workspaces interface {
	// Get retrieves a workspace by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
}
