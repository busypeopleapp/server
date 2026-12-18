package mailing

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// Broker is the subset of the broker handler used by the mailing module.
type Broker interface {
	// RegisterHandler registers a handler for a specific message type.
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	// UnregisterHandler unregisters a handler.
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}

// HealthSettings gives the mail delivery's health check its durations.
type HealthSettings interface {
	// MailsMaxAge is the age of the oldest mail waiting to be sent past
	// which mails are late.
	MailsMaxAge(ctx context.Context) time.Duration
}

// Settings is the subset of the settings handler used by the mailing module.
type Settings interface {
	// GetBool retrieves a boolean setting.
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	// GetInt32 retrieves an int32 setting.
	GetInt32(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (int32, error)
	// GetString retrieves a string setting.
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
	// GetUint16 retrieves a uint16 setting.
	GetUint16(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint16, error)
	// GetUint8 retrieves a uint8 setting.
	GetUint8(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (uint8, error)
}

// Users is the subset of the users handler used by the mailing module.
type Users interface {
	// Get retrieves a user by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Workspaces is the subset of the workspaces handler used by the mailing module.
type Workspaces interface {
	// Get retrieves a workspace by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
}
