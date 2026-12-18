// Package erasures erases a member's data from a workspace (GDPR erasure):
// the membership is closed when it is requested, the rest is deleted or
// anonymized by a background job. See README.md.
package erasures

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/workspaces"
)

const (
	// eraseInterval is how often the job runs.
	eraseInterval = time.Minute
	// eraseTimeout caps one run; a run cut short is taken again by the
	// next one (every step is idempotent).
	eraseTimeout = 10 * time.Minute
)

// Module is the fx module for the erasures.
var Module = fx.Module("erasures",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*adminlogs.Instance),
			new(*broker.Instance),
			new(*files.Instance),
			new(*workspaces.Instance),
		),
	)),
	fx.Invoke(registerHooks),
)

// Instance requests and runs the erasures of members' data.
type Instance struct {
	adminLogs        AdminLogs
	broker           Broker
	files            Files
	workspaces       Workspaces
	db               db.Handler
	logger           *zap.Logger
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	ticker           *time.Ticker
}

// New creates the erasures. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	adminLogs AdminLogs,
	b Broker,
	f Files,
	w Workspaces,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		adminLogs:        adminLogs,
		broker:           b,
		files:            f,
		workspaces:       w,
		db:               handler,
		logger:           log.ComponentLogger(logger, "erasures"),
		runningCtx:       runningCtx,
		runningCtxCancel: cancel,
	}
}

// errStopping is the cause attached to runningCtx when the module shuts
// down.
var errStopping = errors.New("erasures are stopping")

// registerHooks starts the job with the application and stops it with it.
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

// start runs the job every [eraseInterval] until the module stops.
func (i *Instance) start() {
	i.ticker = time.NewTicker(eraseInterval)
	go func() {
		for {
			select {
			case <-i.ticker.C:
				i.runOnce()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
	i.logger.Info("member data erasures started")
}

// runOnce runs the job once, logging its outcome.
func (i *Instance) runOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, eraseTimeout)
	defer cancel()
	n, err := i.EraseOnce(ctx)
	if err != nil {
		i.logger.Warn("member data erasure failed", zap.Error(err))
		return
	}
	if n > 0 {
		i.logger.Info("erased members' data", zap.Int("count", n))
	}
}

// stop halts the job. Safe when it never started.
func (i *Instance) stop() {
	if i.ticker != nil {
		i.ticker.Stop()
	}
	i.runningCtxCancel(errStopping)
}
