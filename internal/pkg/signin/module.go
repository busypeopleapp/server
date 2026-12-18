// Package signin signs users in with the social providers the instance
// configures (Google, Apple, Microsoft, LinkedIn, GitHub) and the
// workspaces' own identity providers (OpenID Connect, SAML): the browser
// goes to the provider, comes back to the server, which hands the web app
// a one-time code it trades for a session. It keeps the users' identities
// at the providers. See README.md.
package signin

import (
	"strings"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/auth"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/connections"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/domains"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/rest"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Module is the fx module of the social sign-ins.
var Module = fx.Module("signin",
	fx.Provide(fx.Annotate(
		newFromConfig,
		fx.From(
			new(*settings.Instance),
			new(*workspacesettings.Instance),
			new(*workspaces.Instance),
			new(*users.Instance),
			new(*auth.I),
			new(*mailing.Instance),
			new(*connections.Instance),
			new(*domains.Instance),
		),
	)),
)

// Instance signs users in with the social providers.
type Instance struct {
	auth         Auth
	connections  Connections
	domains      Domains
	key          settings.SensitiveKey
	providers    *providerCache
	db           db.Handler
	endpoints    Endpoints
	keys         *keySets
	logger       *zap.Logger
	mailing      Mailing
	publicURL    string
	samlMetadata *samlMetadataCache
	settings     Settings
	store        cachestore.Storer
	users        Users
	workspaces   Workspaces
	wsSettings   WorkspaceSettings
}

// New creates the social sign-ins, with the providers at endpoints and the
// API served at publicURL (the providers' callbacks live there).
func New(
	s Settings,
	wsSettings WorkspaceSettings,
	ws Workspaces,
	u Users,
	a Auth,
	m Mailing,
	c Connections,
	d Domains,
	dbHandler db.Handler,
	store cachestore.Storer,
	key settings.SensitiveKey,
	endpoints Endpoints,
	publicURL string,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		auth:         a,
		connections:  c,
		domains:      d,
		key:          key,
		providers:    newProviderCache(),
		db:           dbHandler,
		endpoints:    endpoints,
		keys:         newKeySets(),
		logger:       log.ComponentLogger(logger, "signin"),
		mailing:      m,
		publicURL:    strings.TrimSuffix(publicURL, "/"),
		samlMetadata: newSAMLMetadataCache(),
		settings:     s,
		store:        store,
		users:        u,
		workspaces:   ws,
		wsSettings:   wsSettings,
	}
}

// newFromConfig creates the social sign-ins with the real providers, at the
// API's public URL. Bridged (fx.From) params come first so the annotation
// maps them positionally.
func newFromConfig(
	s Settings,
	wsSettings WorkspaceSettings,
	ws Workspaces,
	u Users,
	a Auth,
	m Mailing,
	c Connections,
	d Domains,
	dbHandler db.Handler,
	store cachestore.Storer,
	key settings.SensitiveKey,
	cfg rest.Config,
	logger *zap.Logger,
) *Instance {
	return New(s, wsSettings, ws, u, a, m, c, d, dbHandler, store, key, DefaultEndpoints(), cfg.PublicURL, logger)
}
