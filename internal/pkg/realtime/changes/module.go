// Package changes stores the live changes members' sockets are told of,
// for the clients that were away to catch up on. They are recorded as their
// broker messages are saved to the outbox, in the same transaction. A
// package of its own, apart from realtime, for its retention setting. See
// the README.md of realtime.
package changes

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/settings"
)

const (
	// cleanInterval is how often the repeated and expired changes are
	// deleted.
	cleanInterval = time.Minute
	// cleanTimeout caps one run, under its interval.
	cleanTimeout = 50 * time.Second
	// compactWindow is how far back a run looks for changes that repeat
	// earlier ones: more than the interval, so a few runs may fail.
	compactWindow = 10 * time.Minute
	// expireBatch is how many expired changes a run deletes at most.
	expireBatch = 10000
	// lockName keeps the job on one server instance at a time.
	lockName = "realtime.changes"
)

const settingsCategory settings.Key = "realtime"

// settingsRetentionDays is how many days a change is kept: a client away
// for longer reloads everything. Setting type: uint16.
const settingsRetentionDays settings.Key = "changes.retention_days"

// errStopping is the cause attached to runningCtx when the module shuts
// down.
var errStopping = errors.New("live changes are stopping")

// Module is the fx module for the stored live changes.
var Module = fx.Module("realtime/changes",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*broker.Instance), new(*realtime.Instance), new(*settings.Instance)),
	)),
	fx.Invoke(registerHooks),
)

// Instance stores the live changes.
type Instance struct {
	broker           Broker
	realtime         Realtime
	settings         Settings
	db               db.Handler
	logger           *zap.Logger
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
}

// New creates the store of the live changes. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(b Broker, rt Realtime, s Settings, handler db.Handler, logger *zap.Logger) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		broker:           b,
		realtime:         rt,
		settings:         s,
		db:               handler,
		logger:           log.ComponentLogger(logger, "realtime", "changes"),
		runningCtx:       runningCtx,
		runningCtxCancel: cancel,
	}
}

// registerHooks records the changes from the broker's messages, gives them
// to the sockets that catch up, and cleans them while the application runs.
// The recorder is set before any start hook runs, so no message is missed.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	i.broker.SetRecorder(i.Record)
	i.realtime.SetChangesReader(i.Replay)
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			i.start()
			return nil
		},
		OnStop: func(context.Context) error {
			i.runningCtxCancel(errStopping)
			return nil
		},
	})
}

func init() {
	if err := settings.RegisterCategory(settings.CategoryRegisterParams{
		Key:   settingsCategory,
		Title: i18n.DefaultLocale.GetC(settings.SETTING_CATEGORY_TITLE_CONTEXT, "Realtime"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_CATEGORY_DESCRIPTION_CONTEXT,
			"Settings for the live events sent to the apps",
		),
	}); err != nil {
		panic(err)
	}
	if err := settings.Register(settings.RegisterParams{
		Key:      settingsRetentionDays,
		Category: settingsCategory,
		Default:  uint16(3),
		Title:    i18n.DefaultLocale.GetC(settings.SETTING_TITLE_CONTEXT, "Live changes retention (days)"),
		Description: i18n.DefaultLocale.GetC(
			settings.SETTING_DESCRIPTION_CONTEXT,
			"How many days an app that was offline can catch up on what changed, from 1 to 30: past it, it reloads everything",
		),
		Min: uint16(1),
		Max: uint16(30),
	}); err != nil {
		panic(err)
	}
}
