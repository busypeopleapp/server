// Package integrations serves the integrations of a workspace to its
// admins (adding, approving, setting up, removing them), the setup
// exchange the integrations call, and the logos of their bots. See
// README.md.
package integrations

import (
	"strings"

	"go.uber.org/fx"
	"go.uber.org/zap"

	module "busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
)

// ResourceID is the REST resource identifier for integrations.
const ResourceID = "integrations"

// Module is the fx module for the integrations resource.
var Module = fx.Module("rest/routes/integrations",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance)),
	)),
	fx.Provide(newPublicURL),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the integrations handlers.
type Resources struct {
	integrations Integrations
	// publicURL is where the API is reached, for the logos' URLs.
	publicURL string
	logger    *zap.Logger
}

// New creates the integrations resource. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(in Integrations, cfg rest.Config, logger *zap.Logger) *Resources {
	return &Resources{
		integrations: in,
		publicURL:    strings.TrimSuffix(cfg.PublicURL, "/"),
		logger:       log.ComponentLogger(logger, "rest", "routes", "integrations"),
	}
}

// newPublicURL provides the integrations handler with the server's public
// URL. It lives here, not in the integrations package, which must not
// import the rest package: the REST auth middleware imports it.
func newPublicURL(cfg rest.Config) module.PublicURL {
	return module.PublicURL(strings.TrimSuffix(cfg.PublicURL, "/"))
}

// registerRoutes registers the integrations routes, the fixed paths
// first.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterPublicRoutes(server)
	r.RegisterAdminRoutes(server)
	r.RegisterCallsRoutes(server)
}
