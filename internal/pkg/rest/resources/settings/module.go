// Package settings handles settings related resources for the Rest server.
package settings

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/appversions"
	"busypeople.tech/server/internal/pkg/gotenberg"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/rest"
	module "busypeople.tech/server/internal/pkg/settings"
)

const (
	// ResourceID is the REST resource identifier for settings.
	ResourceID = "settings"
)

// Module is the fx module for the settings resource.
var Module = fx.Module("rest/routes/settings",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*module.Instance),
			new(*realtime.Instance),
			new(*mailing.Instance),
			new(*gotenberg.Instance),
			new(*mfa.Instance),
			new(*appversions.Instance),
		),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the settings REST resource handlers.
type Resources struct {
	apps     AppVersions
	log      *zap.Logger
	realtime Feature
	mailing  Service
	mfa      MFA
	pdf      Service
	settings Settings
}

// New creates a new Resources instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	settings Settings,
	rt Feature,
	m Service,
	pdf Service,
	mf MFA,
	apps AppVersions,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		apps:     apps,
		log:      log.ComponentLogger(logger, "rest", "routes", "settings"),
		realtime: rt,
		mailing:  m,
		mfa:      mf,
		pdf:      pdf,
		settings: settings,
	}
}

// registerRoutes registers all settings routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetPublicRoute(server)
	r.RegisterGetCategoriesRoute(server)
	r.RegisterGetRoute(server)
	r.RegisterGetKeyRoute(server)
	r.RegisterPatchKeyRoute(server)
}
