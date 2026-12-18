// Package users handles user management.
package users

import (
	"context"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics"
)

// Module is the fx module for the users.
var Module = fx.Module("users",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*adminlogs.Instance), new(*broker.Instance)),
	)),
	fx.Invoke(registerHooks),
)

// Instance is the users handler instance.
type Instance struct {
	adminLogs AdminLogs
	broker    Broker
	cache     cachestore.Storer
	db        db.Handler
	logger    *zap.Logger
}

// New creates a users handler instance. Bridged (fx.From) params come first so
// the annotation maps them positionally.
func New(
	adminLogs AdminLogs,
	broker Broker,
	cache cachestore.Storer,
	db db.Handler,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		adminLogs: adminLogs,
		broker:    broker,
		cache:     cache,
		db:        db,
		logger:    log.ComponentLogger(logger, "users"),
	}
}

// registerHooks wires the metrics of the users into the application
// lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			i.startMetrics()
			return nil
		},
	})
}

// startMetrics sets how the gauges of the users are read.
func (i *Instance) startMetrics() {
	active := metrics.NewCache("the active users", i.logger, func(ctx context.Context) (int64, error) {
		return i.db.Read().GetRepository().CountUsersActive(ctx)
	})
	AccountsActive.Use(func() float64 { return float64(active.Get()) })
}
