// Package home serves the workspace Home and Pulse for the Rest server:
// figures gathered from several domains in one call each, for pages
// loaded often. See README.md.
package home

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspaces"
)

const (
	// ResourceID is the REST resource identifier for Home.
	ResourceID = "home"
)

// Module is the fx module for the Home resource.
var Module = fx.Module("rest/routes/home",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*projects.Instance),
			new(*calendars.Instance),
			new(*chats.Instance),
			new(*documents.Instance),
			new(*notifications.Instance),
			new(*workhours.Instance),
			new(*workspaces.Instance),
		),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the Home handlers.
type Resources struct {
	projects      Projects
	calendars     Calendars
	chats         Chats
	documents     Documents
	notifications Notifications
	workHours     WorkHours
	workspaces    Workspaces
	store         cachestore.Storer
	logger        *zap.Logger
}

// New creates the Home resource. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	p Projects,
	c Calendars,
	ch Chats,
	d Documents,
	n Notifications,
	wh WorkHours,
	w Workspaces,
	store cachestore.Storer,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		projects:      p,
		calendars:     c,
		chats:         ch,
		documents:     d,
		notifications: n,
		workHours:     wh,
		workspaces:    w,
		store:         store,
		logger:        log.ComponentLogger(logger, "rest", "routes", "home"),
	}
}

// registerRoutes registers the Home routes.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterSummaryRoute(server)
	r.RegisterPulseRoute(server)
	r.RegisterTeamRoute(server)
}
