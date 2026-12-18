// Package validations handles validations related resources for the Rest server.
package validations

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
)

const (
	// ResourceID is the REST resource identifier for validations.
	ResourceID = "validations"
)

// Module is the fx module for the validations resource.
var Module = fx.Module("rest/routes/validations",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*auth.I)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the validations REST resource handlers.
type Resources struct {
	auth   Auth
	logger *zap.Logger
}

// New creates a new Resources instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	auth Auth,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		auth:   auth,
		logger: log.ComponentLogger(logger, "rest", "routes", "validations"),
	}
}

// registerRoutes registers all validations routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterPasswordPostRoute(server)
}
