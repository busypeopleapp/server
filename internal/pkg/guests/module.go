// Package guests holds what is common to the people invited by email from
// outside the workspaces, and their invitations to pages and calls. See README.md.
package guests

import (
	"context"
	"errors"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/documents"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/geoip"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
)

// errStopping is the cause attached to runningCtx when the module shuts
// down.
var errStopping = errors.New("guests are stopping")

const (
	cleanerInterval     = time.Hour
	cleanerBatchTimeout = 55 * time.Minute
)

// Module is the fx module for the guests.
var Module = fx.Module("guests",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*chats.Instance),
			new(*documents.Instance),
			new(*files.Instance),
			new(*geoip.Instance),
			new(*mailing.Instance),
			new(*plans.Instance),
			new(*settings.Instance),
			new(*users.Instance),
			new(*workspaces.Instance),
			new(*workspacesettings.Instance),
			new(*workhours.Instance),
		),
	)),
	fx.Invoke(registerHooks),
)

// Instance handles the people invited by email.
type Instance struct {
	chats             Chats
	documents         Documents
	files             Files
	geoip             GeoIP
	mailing           Mailing
	plans             Plans
	settings          Settings
	users             Users
	workspaces        Workspaces
	workspaceSettings WorkspaceSettings
	workHours         WorkHours
	eventCalls        EventCalls
	db                db.Handler
	logger            *zap.Logger
	runningCtx        context.Context
	runningCtxCancel  context.CancelCauseFunc
	cleanerTicker     *time.Ticker
}

// New creates the guests. Bridged (fx.From) params come first so the
// annotation maps them positionally.
func New(
	c Chats,
	d Documents,
	f Files,
	g GeoIP,
	m Mailing,
	p Plans,
	s Settings,
	u Users,
	w Workspaces,
	ws WorkspaceSettings,
	wh WorkHours,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		chats:             c,
		documents:         d,
		files:             f,
		geoip:             g,
		mailing:           m,
		plans:             p,
		settings:          s,
		users:             u,
		workspaces:        w,
		workspaceSettings: ws,
		workHours:         wh,
		db:                handler,
		logger:            log.ComponentLogger(logger, "guests"),
		runningCtx:        runningCtx,
		runningCtxCancel:  cancel,
	}
}

// registerHooks wires the cleaner into the application lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			i.startCleaner()
			i.startCallsCheck()
			return nil
		},
		OnStop: func(_ context.Context) error {
			i.stopCleaner()
			return nil
		},
	})
}
