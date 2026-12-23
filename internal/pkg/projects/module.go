// Package projects handles projects management.
package projects

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// errStopping is the cause attached to runningCtx when the module shuts down.
var errStopping = errors.New("projects is stopping")

const (
	// activitiesCleanerInterval is how often the activities retention
	// sweep runs. One hour matches the adminlogs cleaner cadence — same
	// "drop a few stale rows per hour" workload, no need to tune.
	activitiesCleanerInterval = time.Hour
	// activitiesCleanerBatchTimeout caps a single retention pass. Sized
	// just under the interval so a slow run never overlaps the next one.
	activitiesCleanerBatchTimeout = 55 * time.Minute
)

const settingsCategory settings.Key = "projects"

const (
	// settingsActivitiesRetentionDays is the number of days an activity
	// row is kept before the cleaner drops it. Setting type: uint16.
	settingsActivitiesRetentionDays settings.Key = "activities.retention_days"
)

// Module is the fx module for the projects.
var Module = fx.Module("projects",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*adminlogs.Instance),
			new(*broker.Instance),
			new(*projectevents.Instance),
			new(*plans.Instance),
			new(*settings.Instance),
			new(*workspaces.Instance),
			new(*labels.Instance),
			new(*integrationevents.Instance),
			new(*notifications.Instance),
		),
	)),
	fx.Invoke(registerHooks),
)

// Instance is the projects handler instance.
type Instance struct {
	adminLogs     AdminLogs
	broker        Broker
	live          Live
	labels        Labels
	integrations  IntegrationEvents
	notifications Notifications
	cache         cachestore.Storer
	db            db.Handler
	logger        *zap.Logger
	plans         Plans
	settings      Settings
	workspaces    Workspaces

	// Activities retention cleaner. `runningCtx` is cancelled in
	// `stopCleaner` to unblock the goroutine; `cleanerTicker` drives
	// the periodic sweep.
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	cleanerTicker    *time.Ticker
}

const projectCacheTTL = 10 * time.Minute

// New creates a projects instance. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	adminLogs AdminLogs,
	broker Broker,
	live Live,
	plans Plans,
	settingsH Settings,
	workspaces Workspaces,
	labelsH Labels,
	integrations IntegrationEvents,
	notificationsH Notifications,
	cache cachestore.Storer,
	db db.Handler,
	logger *zap.Logger,
) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		adminLogs:        adminLogs,
		broker:           broker,
		live:             live,
		labels:           labelsH,
		integrations:     integrations,
		notifications:    notificationsH,
		cache:            cache,
		db:               db,
		logger:           log.ComponentLogger(logger, "projects"),
		plans:            plans,
		settings:         settingsH,
		workspaces:       workspaces,
		runningCtx:       runningCtx,
		runningCtxCancel: cancel,
	}
}

// registerHooks wires the describer of the assignment notifications and the
// activities retention cleaner into the application lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			i.notifications.RegisterDescriber(NotificationTaskAssigned, i.DescribeTaskAssigned)
			i.startActivitiesCleaner()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			i.stopActivitiesCleaner(ctx)
			return nil
		},
	})
}

func init() {
	if err := settings.RegisterCategory(
		settings.CategoryRegisterParams{
			Key: settingsCategory,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_CATEGORY_TITLE_CONTEXT,
				"Projects",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
				"Settings for project lifecycle and activity tracking",
			),
		},
	); err != nil {
		panic(err)
	}

	if err := settings.Register(
		settings.RegisterParams{
			Key:      settingsActivitiesRetentionDays,
			Category: settingsCategory,
			Default:  uint16(60),
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Activities retention (days)",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Number of days a project activity is kept before automatic deletion",
			),
			Validator: func(_ context.Context, _ *settings.Instance, value any) error {
				days, _ := value.(uint16)
				if days == 0 {
					return errors.New("must be at least 1 day")
				}
				return nil
			},
		},
	); err != nil {
		panic(err)
	}
}
