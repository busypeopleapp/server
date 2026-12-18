package workspacesettings

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// AdminLogs is the subset of the adminlogs handler used by workspace
// settings.
type AdminLogs interface {
	// Create records a new admin log entry.
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Broker reports the settings a plan change cut, and receives plan
// changes.
type Broker interface {
	// Publish publishes a message to the specified channel.
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
	// RegisterHandler registers a message handler.
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	// UnregisterHandler unregisters a message handler.
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}

// Plans tells what a workspace's plan allows.
type Plans interface {
	Entitlements(ctx context.Context, workspace types.IDV7) (plans.Entitlements, error)
}

// Settings is the subset of the instance settings handler used to read
// the caps of workspace settings.
type Settings interface {
	// GetInt64 returns an int64 instance setting.
	GetInt64(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (int64, error)
	// GetBool returns a bool instance setting.
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
}
