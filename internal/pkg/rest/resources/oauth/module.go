// Package oauth serves, for the web app, the consent to an app's (an MCP client's)
// authorization request, the user's connected apps (their grants and the
// history of their calls) and the apps' logos. See README.md.
package oauth

import (
	"strings"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	module "busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/rest"
)

// ResourceID is the REST resource identifier for OAuth.
const ResourceID = "oauth"

// Module is the fx module for the oauth resource.
var Module = fx.Module("rest/routes/oauth",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*module.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the oauth handlers.
type Resources struct {
	oauth OAuth
	// publicURL is where the API is reached, for the URLs of client logos.
	publicURL string
	logger    *zap.Logger
}

// New creates the oauth resource. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(o OAuth, cfg rest.Config, logger *zap.Logger) *Resources {
	return &Resources{
		oauth:     o,
		publicURL: strings.TrimSuffix(cfg.PublicURL, "/"),
		logger:    log.ComponentLogger(logger, "rest", "routes", "oauth"),
	}
}

// registerRoutes registers the oauth routes, the deeper paths first.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterRequestRoutes(server)
	r.RegisterGrantRoutes(server)
	r.RegisterClientRoutes(server)
}
