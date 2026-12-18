// Package groups holds the groups of members that a workspace's admins
// manage, to grant access to documents at once. See README.md.
package groups

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// Module is the fx module of the groups.
var Module = fx.Module("groups",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*workspaces.Instance), new(*adminlogs.Instance)),
	)),
)

// Instance manages the groups of workspaces.
type Instance struct {
	workspaces Workspaces
	adminLogs  AdminLogs
	db         db.Handler
	logger     *zap.Logger
}

// New creates the groups handler. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(w Workspaces, a AdminLogs, handler db.Handler, logger *zap.Logger) *Instance {
	return &Instance{
		workspaces: w,
		adminLogs:  a,
		db:         handler,
		logger:     log.ComponentLogger(logger, "groups"),
	}
}
