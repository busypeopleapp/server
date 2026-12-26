// Package documents handles documents, their versioned snapshots, and
// the immutable blocks that make up each version.
//
// A document is a thin top-level row carrying name + archive state.
// Content lives in versions (append-only snapshots) and blocks
// (immutable rows linked to versions via documents_versions_blocks).
// Editing a document never mutates a previous version's blocks —
// each save materializes new block rows and a new version that
// references them.
package documents

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// errStopping is the cause attached to runningCtx when the module shuts down.
var errStopping = errors.New("documents is stopping")

const (
	// blocksCleanerInterval is how often the orphan-blocks sweep
	// runs. Matches the projects activity cleaner cadence — same
	// "drop a few stale rows per hour" workload, no tuning needed.
	blocksCleanerInterval = time.Hour
	// blocksCleanerBatchTimeout caps a single sweep. Sized just
	// under the interval so a slow run never overlaps the next one.
	blocksCleanerBatchTimeout = 55 * time.Minute
	// blocksCleanerGracePeriod is the minimum age a block must have
	// before it becomes eligible for deletion. Belt-and-braces
	// against any future code path that inserts blocks outside the
	// join-row-bearing CreateVersion transaction — PG MVCC already
	// hides in-flight TXs from the cleaner, but the grace window
	// makes the contract explicit.
	blocksCleanerGracePeriod = time.Hour
)

// Module is the fx module for the documents.
var Module = fx.Module("documents",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*broker.Instance),
			new(*files.Instance),
			new(*notifications.Instance),
			new(*projects.Instance),
			new(*plans.Instance),
			new(*realtime.Instance),
			new(*workspaces.Instance),
			new(*workspacesettings.Instance),
			new(*labels.Instance),
			new(*integrationevents.Instance),
		),
	)),
	fx.Invoke(registerHooks),
)

// Instance is the documents handler instance.
type Instance struct {
	broker       Broker
	db           db.Handler
	files        Files
	integrations IntegrationEvents
	logger       *zap.Logger
	// notifications notifies the members mentioned in documents.
	notifications Notifications
	projects      Projects
	plans         Plans
	// realtime relays co-editing frames; viewers caches who views what.
	realtime   Realtime
	viewers    viewCache
	workspaces Workspaces
	// workspaceSettings reads `documents.enabled`.
	workspaceSettings WorkspaceSettings
	// labels holds the label categories of pages and their labels.
	labels Labels

	// Orphan-blocks cleaner. `runningCtx` is cancelled in
	// `stopBlocksCleaner` to unblock the goroutine; `cleanerTicker`
	// drives the periodic sweep.
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	cleanerTicker    *time.Ticker
}

// New creates a documents instance. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	broker Broker,
	files Files,
	notifications Notifications,
	projects Projects,
	plans Plans,
	realtime Realtime,
	workspaces Workspaces,
	workspaceSettings WorkspaceSettings,
	labelsH Labels,
	integrations IntegrationEvents,
	db db.Handler,
	logger *zap.Logger,
) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		broker:            broker,
		db:                db,
		files:             files,
		integrations:      integrations,
		logger:            log.ComponentLogger(logger, "documents"),
		notifications:     notifications,
		projects:          projects,
		plans:             plans,
		realtime:          realtime,
		workspaces:        workspaces,
		workspaceSettings: workspaceSettings,
		labels:            labelsH,
		runningCtx:        runningCtx,
		runningCtxCancel:  cancel,
	}
}

// registerHooks wires the reference and project folder handlers, the
// notification describers, the orphan-blocks cleaner and the review,
// reminder and trash jobs into the application lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			if err := i.registerReferenceHandlers(); err != nil {
				return err
			}
			if err := i.registerProjectHandlers(); err != nil {
				return err
			}
			i.notifications.RegisterDescriber(NotificationMention, i.DescribeMention)
			i.notifications.RegisterDescriber(NotificationReviewDue, i.DescribeReviewDue)
			i.notifications.RegisterDescriber(NotificationReminder, i.DescribeReminder)
			i.notifications.RegisterDescriber(NotificationChatReminder, i.DescribeChatReminder)
			i.notifications.RegisterDescriber(NotificationNoteReminder, i.DescribeNoteReminder)
			i.notifications.RegisterDescriber(NotificationComment, i.DescribeComment)
			i.notifications.RegisterDescriber(NotificationTaskComment, i.DescribeTaskComment)
			i.notifications.RegisterDescriber(NotificationApproval, i.DescribeApproval)
			i.notifications.RegisterDescriber(NotificationUpdated, i.DescribeUpdated)
			if err := i.registerFollowerHandlers(); err != nil {
				return err
			}
			if err := i.registerReminderHandlers(); err != nil {
				return err
			}
			i.startBlocksCleaner()
			go i.runReviewsJob()
			go i.runRemindersJob()
			go i.runTrashJob()
			go i.runLiveWritingJob()
			i.registerEditorFrames()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			i.unregisterEditorFrames()
			i.unregisterFollowerHandlers()
			i.unregisterReminderHandlers()
			i.unregisterProjectHandlers()
			i.unregisterReferenceHandlers()
			i.stopBlocksCleaner(ctx)
			return nil
		},
	})
}
