// Package notifications serves members' notifications for the Rest server:
// their inbox, its unread count, marking them read. See README.md.
package notifications

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	module "busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/rest"
)

const (
	// ResourceID is the REST resource identifier for notifications.
	ResourceID = "notifications"
)

// Module is the fx module for the notifications resource.
var Module = fx.Module("rest/routes/notifications",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance), new(*mailing.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the notifications REST resource
// handlers.
type Resources struct {
	notifications Notifications
	mailing       Mailing
	logger        *zap.Logger
}

// New creates a new Resources instance. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(n Notifications, m Mailing, logger *zap.Logger) *Resources {
	return &Resources{
		notifications: n,
		mailing:       m,
		logger:        log.ComponentLogger(logger, "rest", "routes", "notifications"),
	}
}

// registerRoutes registers the notifications routes, literal paths first.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterEmailRoutes(server)
	r.RegisterRoutes(server)
}
