package realtime

import (
	"context"
	"net/http"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5"

	module "busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/realtime/changes"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// Realtime is the subset of the realtime handler used by the resource.
type Realtime interface {
	CreateTicket(ctx context.Context, user, session types.IDV7, native bool) (string, time.Time, error)
	CreateIntegrationTicket(ctx context.Context, t module.IntegrationTicket) (string, time.Time, error)
	ConsumeTicket(ctx context.Context, token string) (module.Ticket, error)
	Serve(ctx context.Context, conn *websocket.Conn, user, session types.IDV7, lastEventID *types.IDV7) error
	ServeIntegration(
		ctx context.Context,
		conn *websocket.Conn,
		t module.IntegrationTicket,
		lastEventID *types.IDV7,
	) error
	SetStatus(ctx context.Context, user types.IDV7, status module.Status) error
	GetPresence(ctx context.Context, users []types.IDV7) ([]module.Presence, error)
}

// Changes is the subset of the stored live changes used by the resource.
type Changes interface {
	List(
		ctx context.Context,
		user types.IDV7,
		workspaces []types.IDV7,
		after types.IDV7,
		page *types.IDV7,
	) (changes.Page, error)
}

// Workspaces is the subset of the workspaces handler used by the resource.
type Workspaces interface {
	GetUserWorkspaces(ctx context.Context, userID types.IDV7, tx ...pgx.Tx) ([]workspaces.Workspace, error)
	IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
}

// OriginChecker tells whether a request comes from an allowed origin.
type OriginChecker interface {
	AllowsOrigin(r *http.Request) bool
}
