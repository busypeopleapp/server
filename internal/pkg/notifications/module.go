// Package notifications holds members' notifications: what happened that
// concerns them (a mention, a reminder...), listed in their inbox, told live
// and by email. See README.md.
package notifications

import (
	"context"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Module is the fx module of the notifications.
var Module = fx.Module("notifications",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*broker.Instance),
			new(*mailing.Instance),
			new(*users.Instance),
			new(*workspaces.Instance),
			new(*realtime.Instance),
			new(*workspacesettings.Instance),
		),
	)),
	fx.Invoke(registerHooks),
)

// Instance manages members' notifications.
type Instance struct {
	broker     Broker
	mailing    Mailing
	users      Users
	workspaces Workspaces
	realtime   Realtime
	settings   WorkspaceSettings
	db         db.Handler
	logger     *zap.Logger
	describers describers

	runningCtx    context.Context
	runningCancel context.CancelFunc
}

// New creates the notifications handler. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(
	b Broker,
	m Mailing,
	u Users,
	w Workspaces,
	r Realtime,
	ws WorkspaceSettings,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	ctx, cancel := context.WithCancel(context.Background())
	return &Instance{
		broker:        b,
		mailing:       m,
		users:         u,
		workspaces:    w,
		realtime:      r,
		settings:      ws,
		db:            handler,
		logger:        log.ComponentLogger(logger, "notifications"),
		runningCtx:    ctx,
		runningCancel: cancel,
	}
}

// registerHooks runs the email digest job while the application runs.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			go i.runEmailsJob()
			return nil
		},
		OnStop: func(context.Context) error {
			i.runningCancel()
			return nil
		},
	})
}
