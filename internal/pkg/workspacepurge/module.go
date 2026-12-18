// Package workspacepurge deletes for good the workspaces deleted longer ago
// than the instance's purge delay, with their files and the bytes behind
// them. See README.md.
package workspacepurge

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// errStopping is the cause attached to runningCtx when the module shuts
// down.
var errStopping = errors.New("workspacepurge is stopping")

const (
	// purgeInterval is how often the purge runs.
	purgeInterval = time.Hour
	// purgeTimeout caps one run, under the interval so runs never overlap.
	purgeTimeout = 55 * time.Minute
)

// Module is the fx module for the workspacepurge.
var Module = fx.Module("workspacepurge",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*files.Instance),
			new(*workspaces.Instance),
		),
	)),
	fx.Invoke(registerHooks),
)

// Instance is the purge of deleted workspaces.
type Instance struct {
	files            Files
	workspaces       Workspaces
	db               db.Handler
	logger           *zap.Logger
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	ticker           *time.Ticker
}

// New creates the purge of deleted workspaces. Bridged (fx.From) params
// come first so the annotation maps them positionally.
func New(f Files, w Workspaces, handler db.Handler, logger *zap.Logger) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		files:            f,
		workspaces:       w,
		db:               handler,
		logger:           log.ComponentLogger(logger, "workspacepurge"),
		runningCtx:       runningCtx,
		runningCtxCancel: cancel,
	}
}

// registerHooks starts the purge with the application and stops it with
// it.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			i.start()
			return nil
		},
		OnStop: func(_ context.Context) error {
			i.stop()
			return nil
		},
	})
}
