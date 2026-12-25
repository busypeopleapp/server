// Package callnodes is the registry of the servers that carry the calls
// (SFU and TURN nodes), and the ring of the keys that sign the room tokens
// and the TURN credentials. See README.md.
package callnodes

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/settings"
)

// Module is the fx module of the call nodes.
var Module = fx.Module("callnodes",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*adminlogs.Instance), new(*settings.Instance)),
	)),
)

// JobsModule runs the maintenance of the keys, on the API server only.
var JobsModule = fx.Module("callnodes.jobs", fx.Invoke(registerHooks))

const (
	// maintainInterval is how often the keys are maintained.
	maintainInterval = 30 * time.Second
	// maintainTimeout caps one maintenance of the keys.
	maintainTimeout = 20 * time.Second
)

// errStopping is the cause of the end of the jobs' context when the
// application stops.
var errStopping = errors.New("call nodes are stopping")

// Instance manages the nodes and the keys of the calls.
type Instance struct {
	adminLogs AdminLogs
	settings  Settings
	db        db.Handler
	key       settings.SensitiveKey
	logger    *zap.Logger
}

// New creates the call nodes handler. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(a AdminLogs, s Settings, handler db.Handler, key settings.SensitiveKey, logger *zap.Logger) *Instance {
	return &Instance{
		adminLogs: a,
		settings:  s,
		db:        handler,
		key:       key,
		logger:    log.ComponentLogger(logger, "callnodes"),
	}
}

// registerHooks maintains the keys when the application starts, then every
// [maintainInterval] until it stops.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	ctx, cancel := context.WithCancelCause(context.Background())
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			go i.maintain(ctx)
			return nil
		},
		OnStop: func(_ context.Context) error {
			cancel(errStopping)
			return nil
		},
	})
}

// maintain runs [Instance.MaintainKeysOnce] until ctx ends, logging its
// failures.
func (i *Instance) maintain(ctx context.Context) {
	ticker := time.NewTicker(maintainInterval)
	defer ticker.Stop()
	for {
		runCtx, cancel := context.WithTimeout(ctx, maintainTimeout)
		if err := i.MaintainKeysOnce(runCtx); err != nil {
			i.logger.Warn("failed to maintain the keys of the calls", zap.Error(err))
		}
		cancel()
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}
