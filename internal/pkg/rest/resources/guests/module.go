// Package guests serves, over REST, the people from outside a workspace
// its members invited, to its admins. See README.md.
package guests

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
)

// ResourceID is the REST resource identifier for the guests of a
// workspace.
const ResourceID = "guests"

// Module is the fx module for the guests resource.
var Module = fx.Module("rest/routes/guests",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the guests handlers.
type Resources struct {
	guests Guests
	logger *zap.Logger
}

// New creates the guests resource. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(g Guests, logger *zap.Logger) *Resources {
	return &Resources{guests: g, logger: log.ComponentLogger(logger, "rest", "routes", "guests")}
}

// registerRoutes registers the guests routes.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterRoutes(server)
}
