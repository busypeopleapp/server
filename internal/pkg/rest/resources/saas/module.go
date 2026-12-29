// Package saas handles the routes a SaaS calls to manage the plans and
// workspaces of the instance. See README.md.
package saas

import (
	"net/http"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/rest/route"
	saasPkg "busypeople.tech/server/internal/pkg/saas"
)

const (
	// ResourceID is the REST resource identifier of the SaaS routes.
	ResourceID = "saas"
)

// Module is the fx module for the saas resource.
var Module = fx.Module("rest/routes/saas",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*saasPkg.Instance)),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies of the SaaS route handlers.
type Resources struct {
	logger *zap.Logger
	saas   SaaS
}

// New creates the SaaS routes. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(s SaaS, logger *zap.Logger) *Resources {
	return &Resources{
		logger: log.ComponentLogger(logger, "rest", "routes", "saas"),
		saas:   s,
	}
}

// registerRoutes registers the SaaS routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterPutPlanRoute(server)
	r.RegisterDeletePlanRoute(server)
	r.RegisterPutWorkspaceRoute(server)
	r.RegisterGetWorkspaceRoute(server)
	r.RegisterDeleteWorkspaceRoute(server)
	r.RegisterPutIntegrationRoute(server)
	r.RegisterCheckPlanRoute(server)
	r.RegisterGetSlugRoute(server)
	r.RegisterGetUsageRoute(server)
}

// withDisabledResponse documents the answer of every route while the SaaS
// API is disabled.
func withDisabledResponse() route.Option {
	return route.WithResponse(http.StatusForbidden, &resterrors.Error{},
		i18n.DefaultLocale.GetD(route.SPECS_DOC_DOMAIN, "The SaaS API is disabled on this instance (SaaSDisabled)"))
}
