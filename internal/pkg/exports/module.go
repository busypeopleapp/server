// Package exports builds archives of a member's data in a workspace (GDPR
// access and portability): asked by the member or an instance admin,
// built by a background job into the storage, downloaded by their
// requester until they expire. See README.md.
package exports

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
)

const (
	// buildInterval is how often the build job runs.
	buildInterval = time.Minute
	// buildTimeout caps one run of the build job; an export cut short
	// counts as a failed attempt.
	buildTimeout = 30 * time.Minute
	// cleanupInterval is how often the expired archives are deleted.
	cleanupInterval = time.Hour
	// cleanupTimeout caps one cleanup.
	cleanupTimeout = 10 * time.Minute
)

// Module is the fx module for the exports.
var Module = fx.Module("exports",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*adminlogs.Instance),
			new(*documents.Instance),
			new(*files.Instance),
			new(*mailing.Instance),
			new(*notifications.Instance),
			new(*storage.Instance),
			new(*users.Instance),
			new(*workspaces.Instance),
		),
	)),
	fx.Invoke(registerHooks, registerDescribers),
)

// Instance requests, builds, serves and deletes the exports of members'
// data.
type Instance struct {
	adminLogs        AdminLogs
	documents        Documents
	files            Files
	mailing          Mailing
	notifications    Notifications
	storage          Storage
	users            Users
	workspaces       Workspaces
	db               db.Handler
	logger           *zap.Logger
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	buildTicker      *time.Ticker
	cleanupTicker    *time.Ticker
}

// New creates the exports. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	adminLogs AdminLogs,
	d Documents,
	f Files,
	m Mailing,
	n Notifications,
	s Storage,
	u Users,
	w Workspaces,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		adminLogs:        adminLogs,
		documents:        d,
		files:            f,
		mailing:          m,
		notifications:    n,
		storage:          s,
		users:            u,
		workspaces:       w,
		db:               handler,
		logger:           log.ComponentLogger(logger, "exports"),
		runningCtx:       runningCtx,
		runningCtxCancel: cancel,
	}
}

// errStopping is the cause attached to runningCtx when the module shuts
// down.
var errStopping = errors.New("exports are stopping")

// registerHooks starts the jobs with the application and stops them with
// it.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			i.start()
			return nil
		},
		OnStop: func(_ context.Context) error {
			i.stop()
			return nil
		},
	})
}

// start runs the build job every [buildInterval] and the cleanup every
// [cleanupInterval], until the module stops.
func (i *Instance) start() {
	i.buildTicker = time.NewTicker(buildInterval)
	i.cleanupTicker = time.NewTicker(cleanupInterval)
	go func() {
		for {
			select {
			case <-i.buildTicker.C:
				i.runBuild()
			case <-i.cleanupTicker.C:
				i.runCleanup()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
	i.logger.Info("member data exports started")
}

// runBuild runs the build job once, logging its outcome.
func (i *Instance) runBuild() {
	ctx, cancel := context.WithTimeout(i.runningCtx, buildTimeout)
	defer cancel()
	n, err := i.BuildOnce(ctx)
	if err != nil {
		i.logger.Warn("member data export run failed", zap.Error(err))
		return
	}
	if n > 0 {
		i.logger.Info("built members' data exports", zap.Int("count", n))
	}
}

// runCleanup deletes the expired archives once, logging its outcome.
func (i *Instance) runCleanup() {
	ctx, cancel := context.WithTimeout(i.runningCtx, cleanupTimeout)
	defer cancel()
	n, err := i.CleanupOnce(ctx)
	if err != nil {
		i.logger.Warn("member data export cleanup failed", zap.Error(err))
		return
	}
	if n > 0 {
		i.logger.Info("deleted expired members' data exports", zap.Int("count", n))
	}
}

// stop halts the jobs. Safe when they never started.
func (i *Instance) stop() {
	if i.buildTicker != nil {
		i.buildTicker.Stop()
	}
	if i.cleanupTicker != nil {
		i.cleanupTicker.Stop()
	}
	i.runningCtxCancel(errStopping)
}
