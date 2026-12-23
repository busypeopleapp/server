// Package workspaces handles workspace related resources for the Rest server.
package workspaces

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/domains"
	"busypeople.tech/server/internal/pkg/erasures"
	"busypeople.tech/server/internal/pkg/files"
	groupsPkg "busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/memberpictures"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/pulse"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/rest/middlewares/locale"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/signin"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	module "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

const (
	// ResourceID is the REST resource identifier for workspaces.
	ResourceID = "workspaces"
)

// Module is the fx module for the workspaces resource.
var Module = fx.Module("rest/routes/workspaces",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*module.Instance),
			new(*workspacesettings.Instance),
			new(*workhours.Instance),
			new(*plans.Instance),
			new(*files.Instance),
			new(*chats.Instance),
			new(*projects.Instance),
			new(*documents.Instance),
			new(*usersPkg.Instance),
			new(*authPkg.I),
			new(*mailing.Instance),
			new(*settings.Instance),
			new(*groupsPkg.Instance),
			new(*pulse.Instance),
			new(*memberpictures.Instance),
			new(*erasures.Instance),
			new(*integrations.Instance),
			new(*mfa.Instance),
			new(*signin.Instance),
			new(*domains.Instance),
			new(*connections.Instance),
			new(*adminlogs.Instance),
			new(*customemoji.Instance),
			new(*invitations.Instance),
		),
	)),
	fx.Invoke(registerRoutes),
)

// Resources holds the dependencies for the workspaces REST resource handlers.
type Resources struct {
	adminLogs    AdminLogs
	auth         Auth
	chats        Chats
	connections  Connections
	db           db.Handler
	domains      Domains
	documents    Counter
	erasures     Erasures
	groups       Groups
	instance     InstanceSettings
	integrations Integrations
	invitations  Invitations
	logger       *zap.Logger
	mailing      Mailing
	mfa          MFA
	signin       SignIn
	pictures     Pictures
	emoji        Emoji
	plans        Plans
	projects     Projects
	// publicURL is where the API is reached, for the bots' logos.
	publicURL  string
	pulse      Pulse
	storage    Storage
	users      Users
	ws         Workspaces
	wsSettings WorkspaceSettings
	workHours  WorkHours
}

// New creates a new Resources instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	ws Workspaces,
	wsSettings WorkspaceSettings,
	workHours WorkHours,
	p Plans,
	storage Storage,
	c Chats,
	projectsList Projects,
	documentsCounter Counter,
	u Users,
	a Auth,
	m Mailing,
	instance InstanceSettings,
	g Groups,
	pl Pulse,
	pictures Pictures,
	e Erasures,
	in Integrations,
	mf MFA,
	si SignIn,
	d Domains,
	cn Connections,
	al AdminLogs,
	em Emoji,
	inv Invitations,
	cfg rest.Config,
	database db.Handler,
	logger *zap.Logger,
) *Resources {
	return &Resources{
		adminLogs:    al,
		auth:         a,
		chats:        c,
		connections:  cn,
		db:           database,
		documents:    documentsCounter,
		erasures:     e,
		groups:       g,
		instance:     instance,
		integrations: in,
		invitations:  inv,
		publicURL:    strings.TrimSuffix(cfg.PublicURL, "/"),
		mailing:      m,
		mfa:          mf,
		signin:       si,
		domains:      d,
		pictures:     pictures,
		emoji:        em,
		users:        u,
		plans:        p,
		projects:     projectsList,
		pulse:        pl,
		storage:      storage,
		logger:       log.ComponentLogger(logger, "rest", "routes", "workspaces"),
		ws:           ws,
		wsSettings:   wsSettings,
		workHours:    workHours,
	}
}

// registerRoutes registers all workspace routes on the REST server.
//
// Registration order matters: gorilla/mux dispatches OPTIONS preflights
// to the first registered route whose path template matches.
//
// Literal-first paths (e.g. `/members`, `/by_slug/{slug}`) MUST
// register before the `/{id}` wildcard. Otherwise an OPTIONS
// preflight for `/workspaces/members` matches `GET /workspaces/{id}`
// (with `id="members"`), the cors middleware looks up that path
// template's config, and the `Range` header registered against
// `/workspaces/members` is not in the allow-list — the browser
// then rejects the preflight.
//
// `/members/{user_id}` is also intentionally registered after the
// bare `/members` literal so OPTIONS for `/workspaces/members`
// resolves to the GET handler rather than the PATCH/DELETE wildcards.
func registerRoutes(r *Resources, server *rest.Server) {
	r.RegisterGetRoute(server)
	r.RegisterPatchRoute(server)
	r.RegisterGetBySlugRoute(server)
	r.RegisterGetSettingsRoute(server)
	r.RegisterGetPlanRoute(server)
	r.RegisterPatchSettingsRoute(server)
	r.RegisterGetWorkHoursRoute(server)
	r.RegisterPutWorkHoursRoute(server)
	r.RegisterGroupRoutes(server)
	r.RegisterGetMembersRoute(server)
	r.RegisterGetActivityRoute(server)
	r.RegisterGetPrincipalsRoute(server)
	r.RegisterGetMembersBatchRoute(server)
	r.RegisterGetMemberRoute(server)
	r.RegisterConnectionRoutes(server)
	r.RegisterDomainRoutes(server)
	r.RegisterEmojiRoutes(server)
	r.RegisterGetByIDRoute(server)
	r.RegisterPostRoute(server)
	r.RegisterPatchIDRoute(server)
	r.RegisterDeleteIDRoute(server)
	r.RegisterPostRestoreRoute(server)
	r.RegisterPostMemberRoute(server)
	r.RegisterPatchMemberRoute(server)
	r.RegisterMemberPictureRoutes(server)
	r.RegisterDeleteMemberRoute(server)
	r.RegisterDeleteMemberSessionsRoute(server)
	r.RegisterDeleteMemberDataRoutes(server)
	r.RegisterPostInvitationRoute(server)
	r.RegisterPutAdminRoute(server)
	r.RegisterDeleteAdminRoute(server)
	r.RegisterPutAdminMemberRoute(server)
	r.RegisterDeleteAdminMemberRoute(server)
	r.RegisterPostAdminInvitationRoute(server)
	r.RegisterPutAdminAdminRoute(server)
	r.RegisterDeleteAdminAdminRoute(server)
}

// grantAdmin checks that the target user is a workspace member, then promotes them to admin.
func (r *Resources) grantAdmin(ctx context.Context, workspaceID, userID, admin types.IDV7) (http.Header, error) {
	loc := locale.Get(ctx)
	if err := r.refuseBot(ctx, userID); err != nil {
		return nil, err
	}

	member, err := r.ws.IsMember(ctx, workspaceID, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to check membership: %w", err)
	}
	if !member {
		return nil, resterrors.NewInvalidRequest(loc.Get("user is not a member of this workspace"))
	}

	if err = r.ws.SetAdmin(ctx, types.NewNullIDV7FromIDV7(&workspaceID), userID, &admin); err != nil {
		return nil, fmt.Errorf("failed to set admin: %w", err)
	}
	return nil, nil
}
