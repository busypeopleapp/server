// Package memberpictures sets and removes the profile pictures of
// workspace members: it stores them with files, makes them the member's
// with workspaces, deletes the ones replaced, and notifies a member whose
// picture an admin changed. See README.md.
package memberpictures

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// Module is the fx module for member pictures.
var Module = fx.Module("memberpictures",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*files.Instance),
			new(*workspaces.Instance),
			new(*notifications.Instance),
		),
	)),
	fx.Invoke(registerDescribers),
)

// Instance is the member pictures handler.
type Instance struct {
	files         Files
	workspaces    Workspaces
	notifications Notifications
	db            db.Handler
	logger        *zap.Logger
}

// New creates the member pictures handler.
func New(f Files, w Workspaces, n Notifications, handler db.Handler, logger *zap.Logger) *Instance {
	return &Instance{
		files:         f,
		workspaces:    w,
		notifications: n,
		db:            handler,
		logger:        log.ComponentLogger(logger, "memberpictures"),
	}
}
