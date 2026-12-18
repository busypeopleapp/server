package exports

import (
	"context"
	"encoding/json"
	"io"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// AdminLogs records the exports instance admins request.
type AdminLogs interface {
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Documents reads the pages put in an archive.
type Documents interface {
	LatestContent(ctx context.Context, id types.IDV7) (json.RawMessage, error)
}

// Files reads the files put in an archive, and the images of its pages.
type Files interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*files.File, error)
	GetContent(ctx context.Context, f *files.File) (io.ReadCloser, error)
}

// Mailing tells the requester their archive is ready, or failed.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Notifications tells the requester, while a member of the workspace,
// their archive is ready, or failed, and how that reads in the digest
// emails.
type Notifications interface {
	Notify(ctx context.Context, tx pgx.Tx, params notifications.NotifyParams) ([]types.IDV7, error)
	RegisterDescriber(kind string, d notifications.Describer)
}

// Storage keeps the archives.
type Storage interface {
	DefaultDriver(ctx context.Context) (types.IDV7, storer.Driver, error)
	Driver(id types.IDV7) (storer.Driver, error)
}

// Users reads the requester, for the language and time zone of their
// archive and mails.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Workspaces reads the workspace exported from.
type Workspaces interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
}
