// Package plans handles plan management.
package plans

import (
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
)

// Module is the fx module for the plans.
var Module = fx.Module("plans",
	fx.Provide(fx.Annotate(New, fx.From(new(*broker.Instance)))),
	fx.Invoke(func(*Instance) {}),
)

// Instance is the plans handler instance.
type Instance struct {
	broker Broker
	cache  cachestore.Storer
	db     db.Handler
	logger *zap.Logger
}

// New creates a plans handler instance. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(
	b Broker,
	cache cachestore.Storer,
	db db.Handler,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		broker: b,
		cache:  cache,
		db:     db,
		logger: log.ComponentLogger(logger, "plans"),
	}
}
