package erasures

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// AdminLogs records the erasures instance admins request.
type AdminLogs interface {
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Broker tells the workspace's sockets a member was erased.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
}

// Files deletes the files of an erased member, with the bytes behind them.
type Files interface {
	Delete(ctx context.Context, id types.IDV7) error
}

// Workspaces reads the workspace and closes the membership.
type Workspaces interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	RemoveMember(ctx context.Context, workspace types.IDV7, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	SetOwner(ctx context.Context, workspace workspaces.Workspace, owner types.NullIDV7, tx ...pgx.Tx) error
}
