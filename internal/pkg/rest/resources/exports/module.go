// Package exports serves the exports of members' data for the Rest server:
// asking for one (a member, or an instance admin), listing the caller's,
// downloading an archive. See README.md.
package exports

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/exports"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
)

const (
	// ResourceID is the REST resource identifier for exports.
	ResourceID = "exports"
)

// Module is the fx module for the exports resource.
var Module = fx.Module("rest/routes/exports",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the exports REST resource handlers.
type Resources struct {
	exports Exports
	logger  *zap.Logger
}

// New creates a new Resources instance. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(e Exports, logger *zap.Logger) *Resources {
	return &Resources{
		exports: e,
		logger:  log.ComponentLogger(logger, "rest", "routes", "exports"),
	}
}

// registerRoutes registers the exports routes, literal paths first.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterRoutes(server)
}
