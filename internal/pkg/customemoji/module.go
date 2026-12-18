// Package customemoji keeps the custom emoji of workspaces: images added
// under a shortcode, used as `:shortcode:`, only ever added or deleted. A
// deleted emoji's shortcode is retired for good. See README.md.
package customemoji

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Module is the fx module for the custom emoji.
var Module = fx.Module("customemoji",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*files.Instance),
			new(*workspaces.Instance),
			new(*workspacesettings.Instance),
			new(*broker.Instance),
			new(*notifications.Instance),
			new(*chats.Instance),
			new(*documents.Instance),
		),
	)),
	fx.Invoke(registerDescribers),
)

// Instance keeps the custom emoji of workspaces.
type Instance struct {
	files         Files
	workspaces    Workspaces
	settings      Settings
	broker        Broker
	notifications Notifications
	chats         Reactions
	comments      Reactions
	db            db.Handler
	logger        *zap.Logger
}

// New creates the custom emoji handler. Bridged (fx.From) params come
// first.
func New(
	f Files,
	w Workspaces,
	s Settings,
	b Broker,
	n Notifications,
	c Reactions,
	cm Reactions,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		files:         f,
		workspaces:    w,
		settings:      s,
		broker:        b,
		notifications: n,
		chats:         c,
		comments:      cm,
		db:            handler,
		logger:        log.ComponentLogger(logger, "customemoji"),
	}
}

// registerDescribers tells notifications how an emoji deletion reads in
// emails.
func registerDescribers(i *Instance) {
	i.notifications.RegisterDescriber(NotificationDeleted, describe)
}
