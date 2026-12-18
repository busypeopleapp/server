// Package adminlogs handles the admin operations audit log.
package adminlogs

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/pkg/config"
)

// errStopping is the cause attached to runningCtx when the module shuts down.
var errStopping = errors.New("adminlogs is stopping")

const (
	cleanerInterval     = time.Hour
	cleanerBatchTimeout = 55 * time.Minute
)

// Module is the fx module for the adminlogs.
var Module = fx.Module("adminlogs",
	fx.Provide(newConfig),
	fx.Provide(New),
	fx.Invoke(registerHooks),
)

// Instance is the adminlogs handler instance.
type Instance struct {
	db               db.Handler
	logger           *zap.Logger
	retentionDays    uint16
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	cleanerTicker    *time.Ticker
}

// New creates a new adminlogs handler instance.
func New(cfg Config, db db.Handler, logger *zap.Logger) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		db:               db,
		logger:           log.ComponentLogger(logger, "adminlogs"),
		retentionDays:    cfg.RetentionDays,
		runningCtx:       runningCtx,
		runningCtxCancel: cancel,
	}
}

// newConfig parses the adminlogs configuration from the environment.
func newConfig() (Config, error) {
	return config.Parse[Config]("ADMINLOGS")
}

// registerHooks wires the adminlogs cleaner into the application lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			i.startCleaner()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			i.stopCleaner(ctx)
			return nil
		},
	})
}
