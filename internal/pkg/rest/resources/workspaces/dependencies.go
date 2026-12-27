package workspaces

import (
	"context"
	"io"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/customemoji"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/domains"
	"busypeople.tech/server/internal/pkg/erasures"
	"busypeople.tech/server/internal/pkg/groups"
	"busypeople.tech/server/internal/pkg/integrations"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/pulse"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/signin"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	module "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Erasures erases members' data from a workspace.
type Erasures interface {
	Request(ctx context.Context, params erasures.RequestParams) error
}

// Users finds or creates the accounts workspace admins add as members.
type Users interface {
	Create(ctx context.Context, params usersPkg.CreateParams, withTX ...pgx.Tx) (usersPkg.User, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (usersPkg.User, error)
	GetByEmail(ctx context.Context, email string, tx ...pgx.Tx) (usersPkg.User, error)
}

// AdminLogs records what workspace admins do to members: signing them
// out.
type AdminLogs interface {
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Auth signs members out of the workspace.
type Auth interface {
	EndWorkspaceSessions(
		ctx context.Context,
		user, workspace types.IDV7,
		keep types.NullIDV7,
		reason auth.EndReason,
		tx ...pgx.Tx,
	) ([]types.IDV7, error)
	ForgetSessions(ctx context.Context, sessions []types.IDV7)
}

// Invitations invites the members who have no password yet.
type Invitations interface {
	Invite(ctx context.Context, params invitations.Params, tx pgx.Tx) (string, error)
}

// Mailing tells members they were signed out, and whether invitations are
// mailed: when the instance has mailing enabled.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// InstanceSettings reads the instance settings shown to workspace admins.
type InstanceSettings interface {
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}

// WorkspaceSettings is the subset of the workspace settings handler used by
// the workspaces resource.
type WorkspaceSettings interface {
	List(ctx context.Context, workspace types.IDV7) ([]workspacesettings.Setting, error)
	String(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (string, error)
	MemberLocale(ctx context.Context, workspace types.IDV7, locale string) (repository.Locale, error)
	Set(
		ctx context.Context,
		workspace types.IDV7,
		changes []workspacesettings.Change,
		actor *types.IDV7,
	) ([]workspacesettings.Setting, error)
	Preview(
		ctx context.Context,
		workspace types.IDV7,
		changes []workspacesettings.Change,
	) ([]workspacesettings.Change, error)
}

// Workspaces is the subset of the workspaces handler used by the workspaces resource.
type Workspaces interface {
	AddMember(ctx context.Context, params module.AddMemberParams, tx ...pgx.Tx) error
	Create(ctx context.Context, params module.CreateParams, tx ...pgx.Tx) (module.Workspace, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (module.Workspace, error)
	GetBySlug(ctx context.Context, slug string, tx ...pgx.Tx) (module.Workspace, error)
	GetMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (module.WorkspaceMember, error)
	GetMembers(
		ctx context.Context,
		workspace types.IDV7,
		users []types.IDV7,
		tx ...pgx.Tx,
	) ([]module.WorkspaceMember, error)
	IsAdmin(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	List(ctx context.Context, params module.ListParams, tx ...pgx.Tx) ([]module.Workspace, int64, error)
	MarkInvited(ctx context.Context, workspace, user types.IDV7, tx ...pgx.Tx) error
	RemoveMember(ctx context.Context, workspace types.IDV7, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	SearchMembers(
		ctx context.Context,
		params module.SearchMembersParams,
		tx ...pgx.Tx,
	) ([]module.WorkspaceMember, int64, error)
	SetAdmin(ctx context.Context, workspace types.NullIDV7, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	UnsetAdmin(ctx context.Context, workspace types.NullIDV7, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	Update(ctx context.Context, id types.IDV7, params module.UpdateParams, tx ...pgx.Tx) (module.Workspace, error)
	Delete(ctx context.Context, id types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	IsManaged(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (bool, error)
	Restore(ctx context.Context, id types.IDV7, admin *types.IDV7, tx ...pgx.Tx) (module.Workspace, error)
	UpdateMember(
		ctx context.Context,
		workspace types.IDV7,
		user types.IDV7,
		update module.MemberUpdate,
		tx ...pgx.Tx,
	) error
	// MembersCount counts the active members of a workspace, as its plan's
	// users quota does.
	MembersCount(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) (int64, error)
	// ExcludedMembersCount counts the active members whose email is
	// outside domains.
	ExcludedMembersCount(ctx context.Context, workspace types.IDV7, domains []string, tx ...pgx.Tx) (int64, error)
}

// Pictures sets and removes members' profile pictures.
type Pictures interface {
	Set(ctx context.Context, workspace, member, actor types.IDV7, body io.Reader) (module.MemberPicture, error)
	Remove(ctx context.Context, workspace, member, actor types.IDV7) error
}

// Emoji lists, adds and deletes the custom emoji of a workspace.
type Emoji interface {
	List(ctx context.Context, workspace types.IDV7) ([]customemoji.Emoji, error)
	Add(ctx context.Context, workspace, actor types.IDV7, shortcode string, body io.Reader) (customemoji.Emoji, error)
	Delete(ctx context.Context, workspace, actor types.IDV7, shortcode string) error
}

// WorkHours reads and changes the working hours of a workspace, and gives
// the time zone of a member, else of the workspace.
type WorkHours interface {
	Get(ctx context.Context, workspace types.IDV7) (workhours.WorkHours, error)
	Location(ctx context.Context, workspace types.IDV7, zone *string) (*time.Location, error)
	Set(
		ctx context.Context,
		workspace types.IDV7,
		schedule workhours.Schedule,
		exempt []types.IDV7,
		actor types.IDV7,
	) (workhours.WorkHours, error)
}

// Plans tells what a workspace's plan allows.
type Plans interface {
	Entitlements(ctx context.Context, workspace types.IDV7) (plans.Entitlements, error)
}

// Storage is the subset of the files handler counting a workspace's storage.
type Storage interface {
	StorageUsed(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) (int64, error)
}

// Chats is the subset of the chats handler counting a workspace's
// messages and call time.
type Chats interface {
	MessagesCount(ctx context.Context, workspace types.IDV7) (int64, error)
	SearchGrantable(ctx context.Context, workspace, user types.IDV7, name string, limit int32) ([]chats.Chat, error)
	CallTimeUsed(ctx context.Context, workspace types.IDV7, now time.Time) (time.Duration, error)
}

// Projects counts the projects of a workspace, lists those a caller can
// see, and adds members to them.
type Projects interface {
	Counter

	List(ctx context.Context, params projects.ListParams, tx ...pgx.Tx) ([]projects.Project, int64, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (projects.Project, error)
	AddMemberWithWorkspace(ctx context.Context, project, user types.IDV7, admin *types.IDV7, tx ...pgx.Tx) error
	GetUserProjectsInWorkspace(
		ctx context.Context,
		userID types.IDV7,
		workspace types.IDV7,
		tx ...pgx.Tx,
	) ([]projects.Project, error)
}

// Counter counts the projects or the documents of a workspace.
type Counter interface {
	CountInWorkspace(ctx context.Context, workspace types.IDV7, tx ...pgx.Tx) (int64, error)
}

// Groups manages the groups of the workspace.
type Groups interface {
	Create(ctx context.Context, params groups.CreateParams, tx ...pgx.Tx) (groups.Group, error)
	Get(ctx context.Context, workspace, id types.IDV7, tx ...pgx.Tx) (groups.Group, error)
	List(ctx context.Context, params groups.ListParams, tx ...pgx.Tx) ([]groups.Group, int64, error)
	Update(
		ctx context.Context,
		workspace, id types.IDV7,
		params groups.UpdateParams,
		tx ...pgx.Tx,
	) (groups.Group, error)
	Delete(ctx context.Context, workspace, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	AddMembers(ctx context.Context, workspace, id types.IDV7, users []types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	RemoveMember(ctx context.Context, workspace, id, user types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error
	Members(
		ctx context.Context,
		workspace, id types.IDV7,
		limit, offset int32,
		tx ...pgx.Tx,
	) ([]groups.Member, int64, error)
}

// Pulse reads what changed in the workspace.
type Pulse interface {
	Feed(ctx context.Context, params pulse.FeedParams) ([]pulse.Event, int64, error)
}

// Integrations gives the integrations behind the workspace's bots.
type Integrations interface {
	Availability(ctx context.Context, workspace types.IDV7) error
	Bots(ctx context.Context, workspace types.IDV7, bots []types.IDV7) (map[types.IDV7]integrations.Integration, error)
}

// MFA tells whether a user has a second factor, which a workspace admin
// needs before requiring one from the workspace's members.
type MFA interface {
	HasFactor(ctx context.Context, user types.IDV7) (bool, error)
}

// Domains manages the domains a workspace proves it owns.
type Domains interface {
	List(ctx context.Context, workspace types.IDV7) ([]domains.Domain, error)
	Add(ctx context.Context, workspace types.IDV7, domain string, admin types.IDV7) (domains.Domain, error)
	Verify(ctx context.Context, workspace, id, admin types.IDV7) (domains.Domain, error)
	Remove(ctx context.Context, workspace, id, admin types.IDV7) error
}

// SignIn tells how members sign in to a workspace.
type SignIn interface {
	PasswordAllowed(ctx context.Context, workspace types.IDV7) (bool, error)
	WorkspaceProviders(ctx context.Context, workspace types.IDV7) ([]string, error)
	WorkspaceConnections(ctx context.Context, workspace types.IDV7) ([]signin.ConnectionStatus, error)
	StartURL(provider string, workspace types.IDV7) string
	CallbackURL(provider string) string
	SAMLMetadataURL(method string) string
}

// Connections manages the workspace's own identity providers.
type Connections interface {
	List(ctx context.Context, workspace types.IDV7) ([]connections.Connection, error)
	Create(
		ctx context.Context,
		workspace types.IDV7,
		p connections.Params,
		admin types.IDV7,
	) (connections.Connection, error)
	Update(
		ctx context.Context,
		workspace, id types.IDV7,
		p connections.Params,
		admin types.IDV7,
	) (connections.Connection, error)
	Delete(ctx context.Context, workspace, id, admin types.IDV7) error
	TestLDAP(ctx context.Context, workspace, id types.IDV7, email string) (connections.LDAPEntry, error)
	Unavailable(ctx context.Context, workspace types.IDV7, kind string) (string, error)
	MethodAllowed(ctx context.Context, workspace types.IDV7, method string) (bool, error)
}
