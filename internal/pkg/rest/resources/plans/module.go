// Package plans handles plan related resources for the Rest server.
package plans

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/rest"
	workspacesPkg "busypeople.tech/server/internal/pkg/workspaces"
)

const (
	// ResourceID is the REST resource identifier for plans.
	ResourceID = "plans"
)

// Module is the fx module for the plans resource.
var Module = fx.Module("rest/routes/plans",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*plans.Instance), new(*workspacesPkg.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the plans REST resource handlers.
type Resources struct {
	logger     *zap.Logger
	plans      Plans
	workspaces Workspaces
}

// New creates a new Resources instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	plans Plans,
	ws Workspaces,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		logger:     log.ComponentLogger(logger, "rest", "routes", "plans"),
		plans:      plans,
		workspaces: ws,
	}
}

// registerRoutes registers all plan routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetRoute(server)
	r.RegisterGetEntriesRoutes(server)
	r.RegisterGetByIDRoute(server)
	r.RegisterPostRoute(server)
	r.RegisterPatchRoute(server)
	r.RegisterDeleteRoute(server)
}
