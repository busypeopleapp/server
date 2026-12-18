// Package files handles file related resources for the Rest server.
package files

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/chats"
	filesPkg "busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
)

const (
	// ResourceID is the REST resource identifier for files.
	ResourceID = "files"
)

// Module is the fx module for the files resource.
var Module = fx.Module("rest/routes/files",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*filesPkg.Instance), new(*chats.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the files REST resource handlers.
type Resources struct {
	chats  Chats
	files  Files
	logger *zap.Logger
}

// New creates a new Resources instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	files Files,
	c Chats,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		chats:  c,
		files:  files,
		logger: log.ComponentLogger(logger, "rest", "routes", "files"),
	}
}

// registerRoutes registers all file routes on the REST server.
//
// Registration order matters: gorilla/mux dispatches OPTIONS preflights to
// the first registered route whose path template matches, and every route
// is registered with both its real method and OPTIONS. The bare `/files`
// routes are therefore registered before any `/{id}` template.
func registerRoutes(r *Resources, server *rest.Server) {
	// Literal paths first, so OPTIONS preflights bind to the right template.
	r.RegisterGetRoute(server)
	r.RegisterPostRoute(server)
	r.RegisterPutUploadRoute(server)

	// Wildcard paths.
	r.RegisterGetByIDRoute(server)
	r.RegisterGetContentRoute(server)
	r.RegisterGetVariantRoute(server)
	r.RegisterPutContentRoute(server)
	r.RegisterDeleteRoute(server)
}
