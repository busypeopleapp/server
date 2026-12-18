// Package signin holds the routes of the sign-ins at the social providers
// and the workspaces' identity providers: the browser's start and callback
// (served outside the REST pipeline, they speak redirects; a SAML identity
// provider posts to its assertion consumer service and reads the
// connection's metadata), the start URLs of a signed-in user (linking an
// identity, confirming it is them), and the providers' state for instance
// admins. See README.md.
package signin

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
	signinPkg "busypeople.tech/server/internal/pkg/signin"
)

// ResourceID is the path prefix of the routes.
const ResourceID = "auth"

// Module is the fx module of the social sign-in routes.
var Module = fx.Module("rest/routes/signin",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*signinPkg.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the social sign-in routes.
type Resources struct {
	logger *zap.Logger
	signin SignIn
}

// New creates the social sign-in routes. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(s SignIn, logger *zap.Logger) *Resources {
	return &Resources{
		logger: log.ComponentLogger(logger, "rest", "routes", "signin"),
		signin: s,
	}
}

// registerRoutes registers the social sign-in routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetProvidersRoute(server)
	r.RegisterPostLinkRoute(server)
	r.RegisterStartRoute(server)
	r.RegisterCallbackRoutes(server)
}
