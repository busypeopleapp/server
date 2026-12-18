// Package mfa holds the REST routes of the users' second factors: adding
// and removing them, recovery codes, trusted browsers, and the instance
// admins' reset.
package mfa

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/log"
	mfaPkg "busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest"
)

// ResourceID is the path prefix of the routes: they are about users.
const ResourceID = "users"

// Module is the fx module for the second factors resource.
var Module = fx.Module("rest/routes/mfa",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*auth.I), new(*mfaPkg.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the second factors routes.
type Resources struct {
	auth   Auth
	logger *zap.Logger
	mfa    MFA
}

// New creates the second factors resource. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(a Auth, m MFA, logger *zap.Logger) *Resources {
	return &Resources{
		auth:   a,
		logger: log.ComponentLogger(logger, "rest", "routes", "mfa"),
		mfa:    m,
	}
}

// registerRoutes registers the second factors routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetRoute(server)
	r.RegisterPostTOTPRoute(server)
	r.RegisterPostTOTPConfirmRoute(server)
	r.RegisterPostWebAuthnOptionsRoute(server)
	r.RegisterPostWebAuthnRoute(server)
	r.RegisterDeleteFactorRoute(server)
	r.RegisterPostRecoveryCodesRoute(server)
	r.RegisterDeleteTrustedBrowserRoute(server)
	r.RegisterDeleteResetRoute(server)
}
