package signin

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Settings reads the instance's sign-in methods and the providers'
// credentials.
type Settings interface {
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}

// WorkspaceSettings reads the sign-in methods and email domains a
// workspace allows.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
	EmailAllowed(ctx context.Context, workspace types.IDV7, email string) (bool, error)
}

// Workspaces finds a sign-in's workspace and its address.
type Workspaces interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (workspaces.Workspace, error)
	BuildLink(ctx context.Context, workspace types.NullIDV7, relativeLink string, tx ...pgx.Tx) (string, error)
}

// Users finds and activates the accounts signing in.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
	GetByEmail(ctx context.Context, email string, tx ...pgx.Tx) (users.User, error)
	Update(
		ctx context.Context,
		auth users.AuthHandler,
		userID types.IDV7,
		params users.UpdateParams,
		withTX ...pgx.Tx,
	) (users.User, error)
}

// Auth checks the invitations an activation answers.
type Auth interface {
	users.AuthHandler
	ParseOneTimeToken(ctx context.Context, tokenStr, usage string, setUsed bool, tx ...pgx.Tx) (users.User, error)
}

// Mailing tells an account activated by a sign-in that it is, and a user
// that their sign-in methods changed.
type Mailing interface {
	Enabled(ctx context.Context) bool
	NewMail(ctx context.Context, msg *mailing.Message, tx ...pgx.Tx) (types.IDV7, error)
}

// Connections are the workspaces' own identity providers.
type Connections interface {
	GetByID(ctx context.Context, id types.IDV7) (connections.Connection, error)
	MethodAllowed(ctx context.Context, workspace types.IDV7, method string) (bool, error)
	Usable(ctx context.Context, workspace types.IDV7) ([]connections.Connection, error)
	PasswordAllowed(ctx context.Context, workspace types.IDV7) (bool, error)
	AuthenticateLDAP(
		ctx context.Context,
		c connections.Connection,
		email, password string,
	) (connections.LDAPEntry, error)
	FindLDAP(ctx context.Context, c connections.Connection, email string) (connections.LDAPEntry, error)
}

// Domains tells which emails a workspace's connections can sign in: those
// on the domains it verified.
type Domains interface {
	Covers(ctx context.Context, workspace types.IDV7, email string) (bool, error)
}
