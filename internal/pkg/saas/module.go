// Package saas lets a SaaS manage the plans and workspaces of the instance
// through signed tokens, and read their usage. See README.md.
package saas

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Module is the fx module for the saas.
var Module = fx.Module("saas",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*auth.I),
			new(*integrations.Instance),
			new(*plans.Instance),
			new(*settings.Instance),
			new(*users.Instance),
			new(*workspaces.Instance),
			new(*workspacesettings.Instance),
		),
	)),
	fx.Invoke(func(*Instance) {}),
)

// Instance is what a SaaS does on the instance.
type Instance struct {
	auth              Auth
	integrations      Integrations
	plans             Plans
	settings          Settings
	users             Users
	workspaces        Workspaces
	workspaceSettings WorkspaceSettings
	db                db.Handler
	logger            *zap.Logger
}

// New creates the SaaS management. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	a Auth,
	in Integrations,
	p Plans,
	s Settings,
	u Users,
	w Workspaces,
	ws WorkspaceSettings,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		auth:              a,
		integrations:      in,
		plans:             p,
		settings:          s,
		users:             u,
		workspaces:        w,
		workspaceSettings: ws,
		db:                handler,
		logger:            log.ComponentLogger(logger, "saas"),
	}
}
