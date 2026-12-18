package handlers

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// Broker is the subset of the broker handler used by the mailing handlers.
type Broker interface {
	// RegisterHandler registers a handler for a specific message type.
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	// UnregisterHandler unregisters a handler.
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}

// Mailing is the subset of the mailing handler used by the mailing handlers.
type Mailing interface {
	// Enabled tells if mailing is enabled.
	Enabled(ctx context.Context) bool
	// NewMail enqueues a new mail for delivery.
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Projects is the subset of the projects handler used by the mailing handlers.
type Projects interface {
	// Get retrieves a project by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Project, error)
	// GetUserProjectsInWorkspace lists the projects of a user in a
	// workspace.
	GetUserProjectsInWorkspace(
		ctx context.Context,
		userID types.IDV7,
		workspace types.IDV7,
		tx ...pgx.Tx,
	) ([]projects.Project, error)
}

// Users is the subset of the users handler used by the mailing handlers.
type Users interface {
	// Get retrieves a user by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// Workspaces is the subset of the workspaces handler used by the mailing handlers.
type Workspaces interface {
	// Get retrieves a workspace by its identifier.
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
}
