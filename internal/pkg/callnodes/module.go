// Package callnodes is the registry of the servers that carry the calls
// (SFU and TURN nodes), and the ring of the keys that sign the room tokens
// and the TURN credentials. See README.md.
package callnodes

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/settings"
)

// Module is the fx module of the call nodes.
var Module = fx.Module("callnodes",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*adminlogs.Instance), new(*settings.Instance), new(*broker.Instance)),
	)),
)

// ControlModule connects the nodes, on the API server only.
var ControlModule = fx.Module("callnodes.control",
	fx.Provide(newControlWithHooks),
)

// JobsModule checks the nodes and maintains the keys, on the API server only.
var JobsModule = fx.Module("callnodes.jobs", fx.Invoke(registerHooks))

const (
	// maintainInterval is how often the nodes are checked, and the keys
	// maintained.
	maintainInterval = 30 * time.Second
	// maintainTimeout caps each of the two.
	maintainTimeout = 10 * time.Second
)

// errStopping is the cause of the end of the jobs' context when the
// application stops.
var errStopping = errors.New("call nodes are stopping")

// Instance manages the nodes and the keys of the calls.
type Instance struct {
	adminLogs AdminLogs
	settings  Settings
	broker    Broker
	db        db.Handler
	key       settings.SensitiveKey
	logger    *zap.Logger
}

// New creates the call nodes handler. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(
	a AdminLogs,
	s Settings,
	b Broker,
	handler db.Handler,
	key settings.SensitiveKey,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		adminLogs: a,
		settings:  s,
		broker:    b,
		db:        handler,
		key:       key,
		logger:    log.ComponentLogger(logger, "callnodes"),
	}
}

// registerHooks runs the jobs when the application starts, then every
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

// publishChange tells every API instance, once the transaction commits, that
// nodes or keys changed.
func (i *Instance) publishChange(ctx context.Context, tx pgx.Tx) error {
	if _, err := i.broker.Publish(ctx, broker.ChannelSettings, messages.NewCallNodesChanged(),
		broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to tell that the call nodes changed: %w", err)
	}
	return nil
}

// maintain runs [Instance.CheckNodesOnce] and [Instance.MaintainKeysOnce]
// until ctx ends, logging their failures.
func (i *Instance) maintain(ctx context.Context) {
	ticker := time.NewTicker(maintainInterval)
	defer ticker.Stop()
	for {
		if err := within(ctx, i.CheckNodesOnce); err != nil {
			i.logger.Warn("failed to check the call nodes", zap.Error(err))
		}
		if err := within(ctx, i.MaintainKeysOnce); err != nil {
			i.logger.Warn("failed to maintain the keys of the calls", zap.Error(err))
		}
		select {
		case <-ticker.C:
		case <-ctx.Done():
			return
		}
	}
}

// within runs a job for [maintainTimeout] at most.
func within(ctx context.Context, run func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, maintainTimeout)
	defer cancel()
	return run(ctx)
}
