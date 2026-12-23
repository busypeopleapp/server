// Package storage handles user-uploaded content (documents, pictures,
// videos, ...). Concrete operations are added incrementally.
package storage

import (
	"context"
	"sync"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// Module is the fx module for the storage.
var Module = fx.Module("storage",
	fx.Provide(fx.Annotate(New, fx.From(new(*workspaces.Instance)))),
	fx.Invoke(registerHooks),
	health.Register(newHealthCheck),
)

// Instance is the storage handler instance.
type Instance struct {
	cache       cachestore.Storer
	db          db.Handler
	logger      *zap.Logger
	plans       *plans.Instance
	storages    map[types.IDV7]storer.Driver
	storagesMtx sync.RWMutex
	workspaces  Workspaces

	// The last health of the storages, see CheckHealth.
	healthMtx  sync.Mutex
	healthAt   time.Time
	healthLast *health.Result
}

// New creates a storage handler instance. The bridged (fx.From) param comes
// first so the annotation maps it positionally.
func New(
	workspaces Workspaces,
	cache cachestore.Storer,
	db db.Handler,
	plans *plans.Instance,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		cache:      cache,
		db:         db,
		logger:     log.ComponentLogger(logger, "storage"),
		plans:      plans,
		storages:   map[types.IDV7]storer.Driver{},
		workspaces: workspaces,
	}
}

// registerHooks refreshes the storage list on application start.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := i.refreshList(ctx); err != nil {
				return err
			}
			i.startMetrics()
			return nil
		},
	})
}

// startMetrics sets how the gauge of the storages is read.
func (i *Instance) startMetrics() {
	used := metrics.NewCache("the bytes the storages hold", i.logger, func(ctx context.Context) (int64, error) {
		return i.db.Read().GetRepository().SumStoragesUsedBytes(ctx)
	})
	storer.OpsUsedBytes.Use(func() float64 { return float64(used.Get()) })
}
