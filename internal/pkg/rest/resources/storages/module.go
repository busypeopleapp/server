// Package storages handles storage related resources for the Rest server.
package storages

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/storage"
)

const (
	// ResourceID is the REST resource identifier for storages.
	ResourceID = "storages"
)

// Module is the fx module for the storages resource.
var Module = fx.Module("rest/routes/storages",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*storage.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the storages REST resource handlers.
type Resources struct {
	logger  *zap.Logger
	storage Storage
}

// New creates a new Resources instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	storage Storage,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		logger:  log.ComponentLogger(logger, "rest", "routes", "storages"),
		storage: storage,
	}
}

// registerRoutes registers all storage routes on the REST server.
//
// Registration order matters: gorilla/mux dispatches OPTIONS preflights to
// the first registered route whose path template matches, and every route
// is registered with both its real method and OPTIONS. Literal sub-paths
// (`/local`, `/s3`, `/validate`) MUST therefore be registered before the
// `/{id}` wildcard, otherwise the preflight for e.g. POST `/storages/validate`
// matches `/{id}` and returns that route's allowed methods instead.
func registerRoutes(r *Resources, server *rest.Server) {
	// Literal paths first, so OPTIONS preflights bind to the right template.
	r.RegisterGetRoute(server)
	r.RegisterPostLocalRoute(server)
	r.RegisterPostS3Route(server)
	r.RegisterPostAzureBlobRoute(server)
	r.RegisterPostValidateRoute(server)

	// Wildcard paths.
	r.RegisterGetByIDRoute(server)
	r.RegisterPatchRoute(server)
	r.RegisterPutDefaultRoute(server)
	r.RegisterDeleteRoute(server)
}
