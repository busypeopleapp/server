// Package identities holds the REST routes of the identities linked to the
// user's account at the social providers: listing and unlinking them
// (linking goes through POST /auth/{provider}/link). See README.md.
package identities

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/signin"
)

// ResourceID is the path prefix of the routes: they are about users.
const ResourceID = "users"

// Module is the fx module of the identities resource.
var Module = fx.Module("rest/routes/identities",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*signin.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the identities routes.
type Resources struct {
	logger *zap.Logger
	signin SignIn
}

// New creates the identities resource. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(s SignIn, logger *zap.Logger) *Resources {
	return &Resources{
		logger: log.ComponentLogger(logger, "rest", "routes", "identities"),
		signin: s,
	}
}

// registerRoutes registers the identities routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetRoute(server)
	r.RegisterDeleteRoute(server)
}
