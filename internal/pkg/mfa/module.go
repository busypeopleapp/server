// Package mfa holds the second factors of the users (authenticator apps
// for now), their recovery codes, the browsers they trust, and the
// challenge a sign-in passes when it needs a second factor.
package mfa

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Module is the fx module for second factors.
var Module = fx.Module("mfa",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*adminlogs.Instance),
			new(*settings.Instance),
			new(*workspacesettings.Instance),
			new(*workspaces.Instance),
			new(*users.Instance),
			new(*mailing.Instance),
		),
	)),
)

// Instance manages second factors.
type Instance struct {
	adminLogs  AdminLogs
	db         db.Handler
	key        settings.SensitiveKey
	logger     *zap.Logger
	mailing    Mailing
	settings   Settings
	store      cachestore.Storer
	users      Users
	workspaces Workspaces
	wsSettings WorkspaceSettings
}

// New creates the second factors handler. Bridged (fx.From) params come
// first so the annotation maps them positionally. key encrypts the TOTP
// secrets, as it does sensitive settings.
func New(
	adminLogs AdminLogs,
	s Settings,
	wsSettings WorkspaceSettings,
	ws Workspaces,
	u Users,
	mail Mailing,
	db db.Handler,
	key settings.SensitiveKey,
	store cachestore.Storer,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		adminLogs:  adminLogs,
		db:         db,
		key:        key,
		logger:     log.ComponentLogger(logger, "mfa"),
		mailing:    mail,
		settings:   s,
		store:      store,
		users:      u,
		workspaces: ws,
		wsSettings: wsSettings,
	}
}
