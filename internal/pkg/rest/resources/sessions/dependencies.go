package sessions

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"

	authPkg "busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mfa"
	"busypeople.tech/server/internal/pkg/signin"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/pkg/types"
)

// Auth is the subset of the auth handler used by the sessions resource.
type Auth interface {
	Classic(ctx context.Context, email, password string, tx ...pgx.Tx) (users.User, error)
	CreateSession(ctx context.Context, params authPkg.CreateSessionParams, tx ...pgx.Tx) (*repository.Session, error)
	CreateToken(ctx context.Context, session *repository.Session) (string, error)
	DeleteSession(ctx context.Context, sessionID types.IDV7, tx ...pgx.Tx) error
	RefreshSession(
		ctx context.Context,
		sess *repository.Session,
		deviceName string,
		withTX ...pgx.Tx,
	) (*repository.Session, string, error)
	Reauthenticated(ctx context.Context, sessionID types.IDV7, tx ...pgx.Tx) (*repository.Session, error)
	// AuthenticatedAt records that the user of a session proved who they
	// are at a given time, in the browser that handed it to the app.
	AuthenticatedAt(ctx context.Context, sessionID types.IDV7, at time.Time, tx ...pgx.Tx) (*repository.Session, error)
	RenameSession(ctx context.Context, sessionID types.IDV7, name string) (*repository.Session, error)
}

// MFA asks for and checks the second factors of the sign-ins.
type MFA interface {
	SignIn(ctx context.Context, pending mfa.Pending, deviceToken string) (mfa.Outcome, error)
	PassChallenge(ctx context.Context, token, kind, code string) (mfa.Pending, error)
	TrustBrowser(ctx context.Context, user, workspace types.IDV7, userAgent string) (mfa.Device, error)
	TrustDays(ctx context.Context, workspace types.IDV7) (int64, error)
	Verify(ctx context.Context, user types.IDV7, kind, code string) error
	StartAssertion(ctx context.Context, user types.IDV7, workspace types.NullIDV7) (mfa.Assertion, error)
	VerifyAssertion(ctx context.Context, user types.IDV7, ceremony string, assertion []byte) error
}

// Users reads the user of a sign-in that passed its second factor.
type Users interface {
	Get(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (users.User, error)
}

// WorkspaceSettings tells whether a workspace allows an email address.
type WorkspaceSettings interface {
	EmailAllowed(ctx context.Context, workspace types.IDV7, email string) (bool, error)
}

// SignIn trades the one-time codes of the sign-ins at providers.
type SignIn interface {
	TradeSignIn(ctx context.Context, code string, workspace types.NullIDV7) (signin.SignedIn, error)
	TradeReauth(ctx context.Context, code string, user types.IDV7) (bool, error)
	// AppCode hands a signed-in browser's session to the app
	// ([signin.ErrBadRedirect] for a redirect that is not the app's).
	AppCode(ctx context.Context, p signin.AppParams) (signin.AppGrant, error)
	// TradeApp trades a code of AppCode and the app's PKCE
	// verifier ([signin.ErrInvalidCode]).
	TradeApp(ctx context.Context, code, verifier string, workspace types.NullIDV7) (signin.SignedIn, error)
	// TradeAppReauth trades a code of AppCode with signin.IntentAppReauth
	// and the app's PKCE verifier for the time the browser confirmed it was
	// the user ([signin.ErrInvalidCode]).
	TradeAppReauth(
		ctx context.Context,
		code, verifier string,
		user types.IDV7,
		workspace types.NullIDV7,
	) (time.Time, error)
	// MethodName is the name of a session's method, none for a password.
	MethodName(ctx context.Context, method string) (string, bool)
	// PasswordAllowed tells whether a workspace lets its members sign in
	// with their password.
	PasswordAllowed(ctx context.Context, workspace types.IDV7) (bool, error)
	// CheckSession checks again, at its refresh, a session opened with a
	// workspace's identity provider ([signin.ErrSessionRevoked]).
	CheckSession(ctx context.Context, user types.IDV7, workspace types.NullIDV7, method string) error
	// LDAPSignIn signs a user in with their directory password
	// ([signin.ErrNoLDAP] when no LDAP connection signs the email in).
	LDAPSignIn(ctx context.Context, p signin.LDAPParams) (signin.SignedIn, error)
	// ReauthLDAP checks the directory password of the user of a session
	// opened with an LDAP connection ([signin.ErrNotAllowed] otherwise).
	ReauthLDAP(ctx context.Context, user types.IDV7, workspace types.NullIDV7, method, password string) (bool, error)
}
