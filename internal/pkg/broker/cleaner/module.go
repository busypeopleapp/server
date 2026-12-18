// Package cleaner runs the outbox retention sweep: a background
// goroutine that periodically deletes published or fatal outbox
// rows older than a configurable age. Lives in a sub-package of
// `broker` rather than the broker package itself because the
// retention age is exposed as a settings entry, and
// `settings` already depends on `broker` for publishing setting-
// update events — adding the reverse direction would create a
// dependency cycle.
package cleaner

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/settings"
)

// errStopping is the cause attached to runningCtx when the module shuts down.
var errStopping = errors.New("outbox cleaner is stopping")

const (
	// cleanerInterval is how often the outbox retention sweep runs.
	// One hour matches the cadence used by the project activities
	// and adminlogs cleaners — same "drop a few stale rows per hour"
	// workload, no need to tune independently.
	cleanerInterval = time.Hour
	// cleanerBatchTimeout caps a single retention pass. Sized just
	// under the interval so a slow run never overlaps the next one.
	cleanerBatchTimeout = 55 * time.Minute
)

const settingsCategory settings.Key = "broker"

const (
	// settingsOutboxRetentionDays is the number of days a published
	// or fatal outbox row is kept before the cleaner drops it.
	// Setting type: uint16. Pending rows (published_at IS NULL AND
	// fatal IS FALSE) are kept regardless of age so a paused broker
	// can resume after a long outage without losing messages.
	settingsOutboxRetentionDays settings.Key = "outbox.retention_days"
)

// Module is the fx module for the outbox cleaner.
var Module = fx.Module("broker/cleaner",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*settings.Instance)),
	)),
	// Force fx to instantiate the cleaner — it has no exported
	// surface so nothing else would pull it in otherwise.
	fx.Invoke(registerHooks),
)

// Instance is the outbox cleaner instance.
type Instance struct {
	db       db.Handler
	logger   *zap.Logger
	settings Settings

	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	cleanerTicker    *time.Ticker
}

// New creates a new outbox cleaner Instance with the given dependencies.
func New(
	settingsH Settings,
	dbH db.Handler,
	logger *zap.Logger,
) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		db:               dbH,
		logger:           log.ComponentLogger(logger, "broker", "cleaner"),
		settings:         settingsH,
		runningCtx:       runningCtx,
		runningCtxCancel: cancel,
	}
}

// registerHooks wires the outbox cleaner into the application lifecycle.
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

func init() {
	if err := settings.RegisterCategory(
		settings.CategoryRegisterParams{
			Key: settingsCategory,
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_CATEGORY_TITLE_CONTEXT,
				"Broker",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
				"Settings for the message broker and its outbox retention",
			),
		},
	); err != nil {
		panic(err)
	}

	if err := settings.Register(
		settings.RegisterParams{
			Key:      settingsOutboxRetentionDays,
			Category: settingsCategory,
			Default:  uint16(30),
			Title: i18n.DefaultLocale.GetC(
				settings.SETTING_TITLE_CONTEXT,
				"Outbox retention (days)",
			),
			Description: i18n.DefaultLocale.GetC(
				settings.SETTING_DESCRIPTION_CONTEXT,
				"Number of days a published or fatal outbox row is kept before automatic deletion",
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
