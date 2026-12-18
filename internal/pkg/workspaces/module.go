// Package workspaces handles workspaces management.
package workspaces

import (
	"context"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/metrics"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// Module is the fx module for the workspaces.
var Module = fx.Module("workspaces",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*adminlogs.Instance),
			new(*broker.Instance),
			new(*plans.Instance),
			new(*settings.Instance),
			new(*workspacesettings.Instance),
		),
	)),
	fx.Invoke(registerHooks),
)

// Instance is the workspaces handler instance.
type Instance struct {
	adminLogs  AdminLogs
	broker     Broker
	cache      cachestore.Storer
	db         db.Handler
	logger     *zap.Logger
	plans      Plans
	settings   Settings
	wsSettings WorkspaceSettings
}

const workspaceCacheTTL = 10 * time.Minute

// New creates a workspaces instance. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	adminLogs AdminLogs,
	broker Broker,
	plans Plans,
	settings Settings,
	wsSettings WorkspaceSettings,
	cache cachestore.Storer,
	db db.Handler,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		adminLogs:  adminLogs,
		broker:     broker,
		cache:      cache,
		db:         db,
		logger:     log.ComponentLogger(logger, "workspaces"),
		plans:      plans,
		settings:   settings,
		wsSettings: wsSettings,
	}
}

// registerHooks wires the metrics of the workspaces into the application
// lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			i.startMetrics()
			return nil
		},
	})
}

// startMetrics sets how the gauges of the workspaces are read.
func (i *Instance) startMetrics() {
	count := metrics.NewCache("the workspaces count", i.logger, func(ctx context.Context) (int64, error) {
		return i.db.Read().GetRepository().CountWorkspaces(ctx)
	})
	members := metrics.NewCache("the active memberships", i.logger, func(ctx context.Context) (int64, error) {
		return i.db.Read().GetRepository().CountActiveMemberships(ctx)
	})
	WorkspacesCount.Use(func() float64 { return float64(count.Get()) })
	MembersActive.Use(func() float64 { return float64(members.Get()) })
}
