// Package workspacesettings holds typed settings that each workspace's
// admins can change (limits, feature switches), bounded by instance
// settings.
package workspacesettings

import (
	"context"
	"fmt"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
)

// Module is the fx module for workspace settings.
var Module = fx.Module("workspacesettings",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*adminlogs.Instance), new(*broker.Instance), new(*settings.Instance), new(*plans.Instance)),
	)),
	fx.Invoke(registerHooks),
)

// Instance reads and changes workspace settings.
type Instance struct {
	adminLogs AdminLogs
	broker    Broker
	db        db.Handler
	logger    *zap.Logger
	plans     Plans
	settings  Settings
	store     cachestore.Storer
}

// New creates a workspace settings handler. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(
	adminLogs AdminLogs,
	b Broker,
	settings Settings,
	p Plans,
	db db.Handler,
	store cachestore.Storer,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		adminLogs: adminLogs,
		broker:    b,
		db:        db,
		logger:    log.ComponentLogger(logger, "workspacesettings"),
		plans:     p,
		settings:  settings,
		store:     store,
	}
}

const cacheTTL = time.Minute

// registerHooks registers the handlers of plan changes while the
// application runs.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			if err := i.broker.RegisterHandler(handlerPlanUpdated, broker.ChannelNormal, messages.TypePlanUpdated,
				i.HandlePlanUpdated); err != nil {
				return fmt.Errorf("failed to register the plan updates handler: %w", err)
			}
			if err := i.broker.RegisterHandler(handlerWorkspacePlanChanged, broker.ChannelNormal,
				messages.TypeWorkspacePlanChanged, i.HandleWorkspacePlanChanged); err != nil {
				return fmt.Errorf("failed to register the workspace plan changes handler: %w", err)
			}
			return nil
		},
		OnStop: func(context.Context) error {
			i.broker.UnregisterHandler(handlerPlanUpdated, broker.ChannelNormal, messages.TypePlanUpdated)
			i.broker.UnregisterHandler(
				handlerWorkspacePlanChanged,
				broker.ChannelNormal,
				messages.TypeWorkspacePlanChanged,
			)
			return nil
		},
	})
}

func cacheKey(workspace string) string {
	return "workspace_settings:" + workspace
}
