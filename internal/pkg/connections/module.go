// Package connections holds a workspace's own identity providers
// (enterprise connections): OpenID Connect, SAML and LDAP.
// It keeps their configuration (encrypted), tells which ones can sign in,
// and whether the workspace still lets its members use a password. The
// sign-in itself is in the signin package. See README.md.
package connections

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Module is the fx module of the enterprise connections.
var Module = fx.Module("connections",
	fx.Provide(fx.Annotate(
		newWithDiscovery,
		fx.From(
			new(*adminlogs.Instance),
			new(*settings.Instance),
			new(*workspacesettings.Instance),
			new(*plans.Instance),
		),
	)),
)

// Instance manages the enterprise connections.
type Instance struct {
	adminLogs  AdminLogs
	db         db.Handler
	directory  Directory
	discoverer Discoverer
	key        settings.SensitiveKey
	logger     *zap.Logger
	plans      Plans
	settings   Settings
	wsSettings WorkspaceSettings
}

// New creates the enterprise connections. Bridged (fx.From) params come
// first so the annotation maps them positionally. key encrypts their
// configuration; discoverer checks an OpenID Connect issuer or SAML
// metadata when saved, and directory talks to the LDAP directories.
func New(
	adminLogs AdminLogs,
	s Settings,
	wsSettings WorkspaceSettings,
	p Plans,
	db db.Handler,
	key settings.SensitiveKey,
	discoverer Discoverer,
	directory Directory,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		adminLogs:  adminLogs,
		db:         db,
		directory:  directory,
		discoverer: discoverer,
		key:        key,
		logger:     log.ComponentLogger(logger, "connections"),
		plans:      p,
		settings:   s,
		wsSettings: wsSettings,
	}
}

// newWithDiscovery is New reaching the identity providers and the
// directories over the network.
func newWithDiscovery(
	adminLogs AdminLogs,
	s Settings,
	wsSettings WorkspaceSettings,
	p Plans,
	db db.Handler,
	key settings.SensitiveKey,
	logger *zap.Logger,
) *Instance {
	return New(adminLogs, s, wsSettings, p, db, key, HTTPDiscoverer{}, NewLDAPDirectory(nil), logger)
}
