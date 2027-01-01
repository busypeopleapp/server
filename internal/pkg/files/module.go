// Package files handles user-uploaded content: the `files` rows, the
// bytes behind them, and the scaled-down variants derived from images.
//
// An upload is a two-step exchange. Create registers the metadata and
// reserves the announced size against the workspace quota, leaving a
// `pending` row. Upload then streams the bytes to the workspace's storage
// driver, measures and hashes them on the way past, and flips the row to
// `ready` in the same transaction that credits the storage's byte counter.
// Splitting the two means a quota or media-type refusal costs the client
// nothing but a small JSON round-trip, and it keeps the body-reading path
// free of any decoding the generated input parsers would otherwise do.
//
// Rows that never reach `ready` are swept by the abandoned-upload cleaner,
// which also drops whatever partial object the failed attempt left behind.
package files

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/workspaces"
)

// errStopping is the cause attached to runningCtx when the module shuts down.
var errStopping = errors.New("files is stopping")

const (
	// pendingCleanerInterval is how often the abandoned-upload sweep
	// runs. Matches the documents blocks cleaner cadence — same "drop a
	// few stale rows per hour" workload, no tuning needed.
	pendingCleanerInterval = time.Hour
	// pendingCleanerBatchTimeout caps a single sweep. Sized just under
	// the interval so a slow run never overlaps the next one.
	pendingCleanerBatchTimeout = 55 * time.Minute
	// pendingCleanerGracePeriod is the minimum age a pending row must
	// have before the sweep claims it. It has to comfortably exceed the
	// longest plausible upload: a client that registered metadata and is
	// still pushing bytes must not have its row deleted mid-transfer.
	pendingCleanerGracePeriod = 24 * time.Hour
	// unattachedGracePeriod is how long a chat file uploaded by a bot waits
	// for the message that attaches it.
	unattachedGracePeriod = 24 * time.Hour
	// pendingCleanerBatchSize caps how many rows one sweep claims, so a
	// large backlog is drained over several passes instead of holding a
	// single long-running transaction.
	pendingCleanerBatchSize = 500
)

// Module is the fx module for the files.
var Module = fx.Module("files",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*plans.Instance),
			new(*settings.Instance),
			new(*storage.Instance),
			new(*workspaces.Instance),
			new(*integrationevents.Instance),
		),
	)),
	fx.Invoke(registerHooks),
)

// Instance is the files handler instance.
type Instance struct {
	db           db.Handler
	logger       *zap.Logger
	plans        Plans
	settings     Settings
	storage      Storage
	workspaces   Workspaces
	integrations IntegrationEvents

	// Abandoned-upload cleaner. `runningCtx` is cancelled in
	// `stopPendingCleaner` to unblock the goroutine; `cleanerTicker`
	// drives the periodic sweep.
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	cleanerTicker    *time.Ticker
}

// New creates a files instance. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	plans Plans,
	settings Settings,
	storage Storage,
	workspaces Workspaces,
	integrations IntegrationEvents,
	db db.Handler,
	logger *zap.Logger,
) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		db:               db,
		logger:           log.ComponentLogger(logger, "files"),
		plans:            plans,
		settings:         settings,
		storage:          storage,
		workspaces:       workspaces,
		integrations:     integrations,
		runningCtx:       runningCtx,
		runningCtxCancel: cancel,
	}
}

// registerHooks wires the upload link secret check and the
// abandoned-upload cleaner into the application lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			if err := i.ensureUploadSecret(ctx); err != nil {
				return err
			}
			i.startPendingCleaner()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			i.stopPendingCleaner(ctx)
			return nil
		},
	})
}
