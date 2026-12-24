// Package users handles user related resources for the Rest server.
package users

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/onboarding"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/signin"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

const (
	// ResourceID is the REST resource identifier for users.
	ResourceID = "users"
)

// Module is the fx module for the users resource.
var Module = fx.Module("rest/routes/users",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*authPkg.I),
			new(*mailing.Instance),
			new(*usersPkg.Instance),
			new(*wsPkg.Instance),
			new(*onboarding.Instance),
			new(*mfa.Instance),
			new(*signin.Instance),
			new(*adminlogs.Instance),
			new(*invitations.Instance),
			new(*workspacesettings.Instance),
			new(*workhours.Instance),
		),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the users REST resource handlers.
type Resources struct {
	adminLogs   AdminLogs
	auth        Auth
	cache       cachestore.Storer
	db          db.Handler
	invitations Invitations
	logger      *zap.Logger
	mailing     Mailing
	mfa         MFA
	onboarding  Onboarding
	signin      Signin
	users       Users
	workspaces  Workspaces
	wsSettings  WorkspaceSettings
	workHours   WorkHours
}

// New creates a new Resources instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	auth Auth,
	mailing Mailing,
	users Users,
	workspaces Workspaces,
	onboarding Onboarding,
	m MFA,
	signin Signin,
	adminLogs AdminLogs,
	inv Invitations,
	wsSettings WorkspaceSettings,
	workHours WorkHours,
	cache cachestore.Storer,
	db db.Handler,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		adminLogs:   adminLogs,
		auth:        auth,
		cache:       cache,
		db:          db,
		invitations: inv,
		logger:      log.ComponentLogger(logger, "rest", "routes", "users"),
		mailing:     mailing,
		mfa:         m,
		onboarding:  onboarding,
		signin:      signin,
		users:       users,
		workspaces:  workspaces,
		wsSettings:  wsSettings,
		workHours:   workHours,
	}
}

// registerRoutes registers all users routes on the REST server, literal
// paths before the `/{id}` wildcards: the router takes the first route
// whose path matches, so `/recover` would otherwise be read as an id (and
// its CORS preflight given the methods of `/{id}`).
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetRoute(server)
	r.RegisterPostRoute(server)
	r.RegisterRecoverPatchRoute(server)
	r.RegisterActivatePatchRoute(server)
	r.RegisterRecoverPostRoute(server)
	r.RegisterPatchMeRoute(server)
	r.RegisterPatchMePasswordRoute(server)
	r.RegisterSessionsRoutes(server)
	r.RegisterOnboardingRoutes(server)
	r.RegisterGetByIDRoute(server)
	r.RegisterGetWorkspacesRoute(server)
	r.RegisterPatchByIDRoute(server)
	r.RegisterPatchNamesRoute(server)
	r.RegisterPatchNamesByIDRoute(server)
	r.RegisterDeleteSessionsByIDRoute(server)
}
