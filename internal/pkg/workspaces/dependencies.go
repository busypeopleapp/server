package workspaces

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// AdminLogs is the subset of the adminlogs handler used by the workspaces module.
type AdminLogs interface {
	// Create records a new admin log entry.
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Broker is the subset of the broker handler used by the workspaces module.
type Broker interface {
	// Publish publishes a message to the specified channel.
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
}

// Plans is the subset of the plans handler used by the workspaces module.
type Plans interface {
	// Delete deletes a plan no workspace has.
	Delete(ctx context.Context, id types.IDV7, tx ...pgx.Tx) error
	// Forget drops the cached plan.
	Forget(ctx context.Context, id types.IDV7)
	// Get retrieves a plan by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (*plans.Plan, error)
	// ForgetWorkspace drops the cached plan of a workspace.
	ForgetWorkspace(ctx context.Context, workspace types.IDV7)
}

// WorkspaceSettings tells which member names and pictures a workspace uses,
// and which email domains it allows, and sets its default language.
type WorkspaceSettings interface {
	// DisabledNameField names a member name being set that the workspace
	// does not use ("title", "nickname"), "" when it uses them all.
	DisabledNameField(ctx context.Context, workspace types.IDV7, title, nickname *string) (string, error)
	// MemberPicturesUsed tells whether members have profile pictures in
	// the workspace.
	MemberPicturesUsed(ctx context.Context, workspace types.IDV7) (bool, error)
	// EmailDomains returns the email domains the workspace allows, nil
	// allowing all.
	EmailDomains(ctx context.Context, workspace types.IDV7) ([]string, error)
	// SetTx changes settings of the workspace in a transaction.
	SetTx(
		ctx context.Context,
		tx pgx.Tx,
		workspace types.IDV7,
		changes []workspacesettings.Change,
		actor *types.IDV7,
	) error
	// Forget drops the cached settings of the workspace.
	Forget(ctx context.Context, workspace types.IDV7)
}

// Settings is the subset of the settings handler used by the workspaces module.
type Settings interface {
	// GetBool retrieves a boolean setting.
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	// GetString retrieves a string setting.
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
}
