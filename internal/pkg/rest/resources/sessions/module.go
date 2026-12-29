// Package sessions handles session related resources for the Rest server.
package sessions

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// ResourceID is the unique identifier for the sessions resource.
const (
	ResourceID = "sessions"
)

// Module is the fx module for the sessions resource.
var Module = fx.Module("rest/routes/sessions",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*auth.I),
			new(*mfa.Instance),
			new(*users.Instance),
			new(*workspacesettings.Instance),
			new(*signin.Instance),
		),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the sessions routes.
type Resources struct {
	auth       Auth
	mfa        MFA
	signin     SignIn
	users      Users
	wsSettings WorkspaceSettings
	db         db.Handler
	logger     *zap.Logger
}

// New creates a new sessions Resources instance. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(
	auth Auth,
	m MFA,
	u Users,
	wsSettings WorkspaceSettings,
	s SignIn,
	db db.Handler,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		auth:       auth,
		mfa:        m,
		signin:     s,
		users:      u,
		wsSettings: wsSettings,
		db:         db,
		logger:     log.ComponentLogger(logger, "rest", "routes", "sessions"),
	}
}

// registerRoutes registers all sessions routes on the REST server.
func registerRoutes(r *Resources, server *rest.Server) {
	// The answers hold the token of the session, at the same URL for
	// everyone.
	server.NoStore(ResourceID)
	r.RegisterGetRoute(server)
	r.RegisterPostRoute(server)
	r.RegisterHeadRoute(server)
	r.RegisterDeleteRoute(server)
	r.RegisterPatchRoute(server)
	r.RegisterRefreshGetRoute(server)
	r.RegisterPostMFARoute(server)
	r.RegisterPostReauthOptionsRoute(server)
	r.RegisterPostReauthRoute(server)
	r.RegisterPostAppRoute(server)
}
