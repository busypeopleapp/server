package initialization

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/callnodes"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// Auth gives the one-time tokens of the recovery mail of an admin.
type Auth interface {
	GetOneTimeToken(ctx context.Context, user types.IDV7, usage string, tx ...pgx.Tx) (string, time.Time, error)
	GetValidOneTimeToken(ctx context.Context, user types.IDV7, usage string, tx ...pgx.Tx) (string, time.Time, error)
}

// CallNodes registers the SFU and TURN servers of the calls.
type CallNodes interface {
	Seed(ctx context.Context, nodes []callnodes.InitNode) (int, error)
}

// Mailing queues the recovery mail of an admin.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Settings is the subset of the settings handler used by the initialization module.
type Settings interface {
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
	Set(ctx context.Context, category, key settings.Key, value any) error
}

// Storage creates the default storage of an unattended initialization.
type Storage interface {
	CreateS3(ctx context.Context, name string, settings storer.S3Settings) (*storage.Storage, error)
	CreateAzureBlob(ctx context.Context, name string, settings storer.AzureBlobSettings) (*storage.Storage, error)
	DefaultDriver(ctx context.Context) (types.IDV7, storer.Driver, error)
	List(ctx context.Context, params storage.ListParams) ([]*storage.Storage, int64, error)
	SetDefault(ctx context.Context, id types.IDV7) error
}

// Users reads the admin an unattended initialization created.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Workspaces is the subset of the workspaces handler used by the initialization module.
type Workspaces interface {
	AddMember(ctx context.Context, params workspaces.AddMemberParams, tx ...pgx.Tx) error
	Count(ctx context.Context, tx ...pgx.Tx) (int64, error)
	Create(ctx context.Context, params workspaces.CreateParams, tx ...pgx.Tx) (workspaces.Workspace, error)
}
