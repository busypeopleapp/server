// Package domains holds the domains a workspace proves it owns with a DNS
// TXT record. A verified domain lets the workspace's own identity providers
// sign in the emails of that domain.
package domains

import (
	"context"
	"errors"
	"net"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
)

// Module is the fx module of the verified domains.
var Module = fx.Module("domains",
	fx.Provide(fx.Annotate(
		newWithResolver,
		fx.From(new(*adminlogs.Instance)),
	)),
	fx.Invoke(registerHooks),
)

// Instance manages the workspaces' domains.
type Instance struct {
	adminLogs        AdminLogs
	db               db.Handler
	logger           *zap.Logger
	resolver         Resolver
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	checkerTicker    *time.Ticker
}

// New creates the domains handler. resolver looks up the TXT records.
func New(adminLogs AdminLogs, resolver Resolver, db db.Handler, logger *zap.Logger) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		adminLogs:        adminLogs,
		db:               db,
		logger:           log.ComponentLogger(logger, "domains"),
		resolver:         resolver,
		runningCtx:       runningCtx,
		runningCtxCancel: cancel,
	}
}

// errStopping is the cause attached to runningCtx when the module shuts
// down.
var errStopping = errors.New("domains is stopping")

// newWithResolver is New with the system's DNS resolver.
func newWithResolver(adminLogs AdminLogs, db db.Handler, logger *zap.Logger) *Instance {
	return New(adminLogs, net.DefaultResolver, db, logger)
}

// registerHooks runs the daily checks while the server runs.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			i.startChecker()
			return nil
		},
		OnStop: func(_ context.Context) error {
			i.stopChecker()
			return nil
		},
	})
}
