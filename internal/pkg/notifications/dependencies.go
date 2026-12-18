package notifications

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Broker publishes the live notifications.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
}

// Mailing queues the email digests.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Users reads the recipients of the digests.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Workspaces reads the workspaces of the digests.
type Workspaces interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
}

// Realtime tells who is online, whose batched digest waits.
type Realtime interface {
	GetPresence(ctx context.Context, users []types.IDV7) ([]realtime.Presence, error)
}

// WorkspaceSettings reads the workspace time zone, for daily digests, and
// whether it uses nicknames.
type WorkspaceSettings interface {
	String(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (string, error)
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
}
