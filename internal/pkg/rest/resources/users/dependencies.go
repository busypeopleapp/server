package users

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/invitations"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/onboarding"
	usersPkg "busypeople.tech/server/internal/pkg/users"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// AdminLogs records what admins do to users: signing them out.
type AdminLogs interface {
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Auth is the subset of the auth handler used by the users resource.
type Auth interface {
	CreateSession(ctx context.Context, params auth.CreateSessionParams, tx ...pgx.Tx) (*repository.Session, error)
	CreateToken(ctx context.Context, session *repository.Session) (string, error)
	CheckPassword(usr usersPkg.User, password string) (bool, error)
	CryptPassword(password string) (string, error)
	EndOtherSessions(
		ctx context.Context,
		user types.IDV7,
		keep types.NullIDV7,
		reason auth.EndReason,
		tx ...pgx.Tx,
	) ([]types.IDV7, error)
	EndUserSession(ctx context.Context, user, session types.IDV7, reason auth.EndReason, tx ...pgx.Tx) error
	ForgetSessions(ctx context.Context, sessions []types.IDV7)
	GetOneTimeToken(ctx context.Context, user types.IDV7, usage string, tx ...pgx.Tx) (string, time.Time, error)
	GetValidOneTimeToken(ctx context.Context, user types.IDV7, usage string, tx ...pgx.Tx) (string, time.Time, error)
	ParseOneTimeToken(
		ctx context.Context,
		tokenStr string,
		usage string,
		setUsed bool,
		tx ...pgx.Tx,
	) (usersPkg.User, error)
	ListUserSessions(
		ctx context.Context,
		user, current types.IDV7,
		offset, limit int32,
	) ([]*repository.SelectSessionsActiveByUserRow, int64, error)
	ValidatePassword(ctx context.Context, password string) error
}

// Mailing is the subset of the mailing handler used by the users resource.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Users is the subset of the users handler used by the users resource.
type Users interface {
	Create(ctx context.Context, params usersPkg.CreateParams, withTX ...pgx.Tx) (usersPkg.User, error)
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (usersPkg.User, error)
	GetByEmail(ctx context.Context, email string, tx ...pgx.Tx) (usersPkg.User, error)
	List(ctx context.Context, params usersPkg.ListParams, tx ...pgx.Tx) ([]usersPkg.User, int64, error)
	Update(
		ctx context.Context,
		auth usersPkg.AuthHandler,
		userID types.IDV7,
		params usersPkg.UpdateParams,
		withTX ...pgx.Tx,
	) (usersPkg.User, error)
}

// Invitations invites the users created.
type Invitations interface {
	Invite(ctx context.Context, params invitations.Params, tx pgx.Tx) (string, error)
}

// WorkspaceSettings reads the default language of a workspace.
type WorkspaceSettings interface {
	String(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (string, error)
}

// WorkHours gives the time zone of a member, else of the workspace.
type WorkHours interface {
	Location(ctx context.Context, workspace types.IDV7, zone *string) (*time.Location, error)
}

// Workspaces is the subset of the workspaces handler used by the users resource.
type Workspaces interface {
	AddMember(ctx context.Context, params wsPkg.AddMemberParams, tx ...pgx.Tx) error
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (wsPkg.Workspace, error)
	GetUserWorkspaceMemberships(
		ctx context.Context,
		userID types.IDV7,
		tx ...pgx.Tx,
	) ([]wsPkg.WorkspaceMembership, error)
	GetUserWorkspaces(ctx context.Context, userID types.IDV7, tx ...pgx.Tx) ([]wsPkg.Workspace, error)
	IsMember(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
	CheckNamesUsed(ctx context.Context, workspace types.IDV7, names wsPkg.MemberNames) error
}

// Onboarding reads and changes the caller's "Get set up" checklist.
type Onboarding interface {
	Get(ctx context.Context, workspace, user types.IDV7) (onboarding.Checklist, error)
	Skip(ctx context.Context, workspace, user types.IDV7, step onboarding.Step, skip bool) (onboarding.Checklist, error)
	Dismiss(ctx context.Context, workspace, user types.IDV7, dismiss bool) (onboarding.Checklist, error)
	Reset(ctx context.Context, workspace, user types.IDV7) (onboarding.Checklist, error)
	Done(ctx context.Context, workspace, user types.IDV7, step onboarding.Step) (onboarding.Checklist, error)
}

// MFA is the subset of the second factors handler used by the users
// resource: activation applies the workspace's requirement, a password
// recovery forgets the trusted browsers.
type MFA interface {
	ForgetBrowsers(ctx context.Context, user types.IDV7, tx ...pgx.Tx) error
	HasFactor(ctx context.Context, user types.IDV7) (bool, error)
	Required(ctx context.Context, workspace types.IDV7) (bool, error)
}

// Signin names the sign-in method of a session: its identity provider or
// connection.
type Signin interface {
	MethodName(ctx context.Context, method string) (string, bool)
}
