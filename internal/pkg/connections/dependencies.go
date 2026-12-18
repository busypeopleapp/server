package connections

import (
	"context"
	"crypto/tls"

	"github.com/go-ldap/ldap/v3"
	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// AdminLogs records the changes of the connections.
type AdminLogs interface {
	// Create records a new admin log entry.
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Settings reads the instance's switch of the enterprise connections.
type Settings interface {
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
}

// WorkspaceSettings reads the workspace's password switch.
type WorkspaceSettings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
}

// Plans reads whether the workspace's plan includes the connections.
type Plans interface {
	Entitlements(ctx context.Context, workspace types.IDV7) (plans.Entitlements, error)
}

// Discoverer checks an identity provider: an OpenID Connect issuer's
// discovery document, or reads SAML metadata.
type Discoverer interface {
	Discover(ctx context.Context, issuer string) error
	SAMLMetadata(ctx context.Context, url string) ([]byte, error)
}

// Directory talks to the LDAP directories ([LDAPDirectory]).
type Directory interface {
	Check(ctx context.Context, cfg LDAPConfig) error
	Find(ctx context.Context, cfg LDAPConfig, email string) (LDAPEntry, error)
	Authenticate(ctx context.Context, cfg LDAPConfig, email, password string) (LDAPEntry, error)
}

// LDAPConn is a connection to an LDAP directory (*ldap.Conn).
type LDAPConn interface {
	StartTLS(config *tls.Config) error
	Bind(username, password string) error
	Search(searchRequest *ldap.SearchRequest) (*ldap.SearchResult, error)
	Close() error
}
