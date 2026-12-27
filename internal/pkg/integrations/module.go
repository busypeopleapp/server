// Package integrations lets workspaces add integrations: services run
// outside the server that join a workspace as a bot, call the REST API
// with their own tokens and receive its events. It holds their manifests
// and approvals, their bots, the setup exchange, their secrets and access
// tokens, and the daily manifest refresh. See README.md.
package integrations

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// errStopping is the cause attached to runningCtx when the module shuts
// down.
var errStopping = errors.New("integrations is stopping")

const (
	// workerInterval is how often the worker refreshes the manifests due
	// and deletes the expired tokens.
	workerInterval = 10 * time.Minute
	// workerBatch is the most manifests refreshed at each run.
	workerBatch = 100
)

// Module is the fx module for the integrations.
var Module = fx.Module("integrations",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*adminlogs.Instance),
			new(*broker.Instance),
			new(*notifications.Instance),
			new(*plans.Instance),
			new(*settings.Instance),
			new(*users.Instance),
			new(*workspaces.Instance),
			new(*workspacesettings.Instance),
			new(*workhours.Instance),
		),
	)),
	fx.Provide(newFetcher),
	fx.Provide(newWebhookSender),
	fx.Invoke(registerHooks),
	fx.Invoke(fx.Annotate(registerRealtime, fx.From(new(*realtime.Instance)))),
)

// PublicURL is the server's public URL (REST_PUBLIC_URL): where
// integrations exchange their setup code and get their tokens. The
// integrations REST resource provides it: this package must not import
// the rest package, as the REST auth middleware imports it.
type PublicURL string

// Instance manages the integrations.
type Instance struct {
	adminLogs      AdminLogs
	broker         Broker
	notifications  Notifications
	plans          Plans
	settings       Settings
	users          Users
	workspaces     Workspaces
	wsSettings     WorkspaceSettings
	workHours      WorkHours
	pages          Pages
	calendarEvents CalendarEvents
	fetcher        Fetcher
	sender         WebhookSender
	sensitiveKey   settings.SensitiveKey
	publicURL      PublicURL
	cache          cachestore.Storer
	db             db.Handler
	logger         *zap.Logger
	runningCtx     context.Context
	runningCancel  context.CancelCauseFunc
	ticker         *time.Ticker
	done           chan struct{}

	// limits keeps the calls per minute of the workspaces (see CountCall).
	limitsMu sync.Mutex
	limits   map[types.IDV7]cachedLimit
	// calls queues the calls for the history; callsStop stops their
	// writer, which closes callsDone once it wrote the last ones.
	calls     chan CallParams
	callsStop chan struct{}
	callsDone chan struct{}
	// The delivery worker: wakeUp asks for a round, flight counts the
	// sends running by integration.
	wakeUp         chan struct{}
	deliveriesDone chan struct{}
	flightMu       sync.Mutex
	flight         map[types.IDV7]int
}

// New creates the integrations handler. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(
	adminLogs AdminLogs,
	b Broker,
	n Notifications,
	p Plans,
	s Settings,
	u Users,
	w Workspaces,
	ws WorkspaceSettings,
	hours WorkHours,
	pages Pages,
	calendarEvents CalendarEvents,
	fetcher Fetcher,
	sender WebhookSender,
	sensitiveKey settings.SensitiveKey,
	publicURL PublicURL,
	cache cachestore.Storer,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		adminLogs:      adminLogs,
		broker:         b,
		notifications:  n,
		plans:          p,
		settings:       s,
		users:          u,
		workspaces:     w,
		wsSettings:     ws,
		workHours:      hours,
		pages:          pages,
		calendarEvents: calendarEvents,
		fetcher:        fetcher,
		sender:         sender,
		sensitiveKey:   sensitiveKey,
		publicURL:      PublicURL(strings.TrimSuffix(string(publicURL), "/")),
		cache:          cache,
		db:             handler,
		logger:         log.ComponentLogger(logger, "integrations"),
		runningCtx:     runningCtx,
		runningCancel:  cancel,
		limits:         map[types.IDV7]cachedLimit{},
		calls:          make(chan CallParams, callQueueSize),
		wakeUp:         make(chan struct{}, 1),
		flight:         map[types.IDV7]int{},
	}
}

// Start registers the notification describers and the handler of the
// changes integrations hear about, and starts the workers: the manifests
// refresh, the writer of the call history and the webhook deliveries.
func (i *Instance) Start() error {
	i.registerDescribers()
	if err := i.registerSourceHandler(); err != nil {
		return err
	}
	i.callsStop = make(chan struct{})
	i.callsDone = make(chan struct{})
	go i.writeCalls(i.callsStop, i.callsDone)
	i.deliveriesDone = make(chan struct{})
	go i.runDeliveries()
	i.ticker = time.NewTicker(workerInterval)
	i.done = make(chan struct{})
	go func() {
		defer close(i.done)
		for {
			select {
			case <-i.runningCtx.Done():
				return
			case <-i.ticker.C:
				i.Work(i.runningCtx)
			}
		}
	}()
	return nil
}

// Stop stops the handler and the workers, and waits for them, the writer
// of the call history writing the calls queued.
func (i *Instance) Stop(ctx context.Context) {
	i.runningCancel(errStopping)
	if i.callsStop != nil {
		close(i.callsStop)
		select {
		case <-i.callsDone:
		case <-ctx.Done():
		}
	}
	if i.ticker == nil {
		return
	}
	i.unregisterSourceHandler()
	i.ticker.Stop()
	for _, done := range []chan struct{}{i.done, i.deliveriesDone} {
		select {
		case <-done:
		case <-ctx.Done():
		}
	}
}

// Work runs the worker once, under an exclusive lock across instances:
// it refreshes the manifests fetched a day ago or more, deletes the
// expired tokens, the calls older than the retention
// ([SettingsCallsRetentionDays]) and the events past theirs.
func (i *Instance) Work(ctx context.Context) {
	if _, err := db.RunExclusive(ctx, i.db, "integrations.worker", func(ctx context.Context, _ pgx.Tx) error {
		i.refreshDue(ctx)
		i.cleanEvents(ctx)
		n, err := i.db.Write().GetRepository().DeleteExpiredIntegrationTokens(ctx)
		if err != nil {
			return db.Error(err)
		}
		if n > 0 {
			i.logger.Debug("deleted expired integration tokens", zap.Int64("count", n))
		}
		if err = i.deleteOldCalls(ctx); err != nil {
			i.logger.Warn("failed to delete old integration calls", zap.Error(err))
		}
		return nil
	}); err != nil && !errors.Is(err, context.Canceled) {
		i.logger.Warn("integrations worker failed", zap.Error(err))
	}
}

// newFetcher provides the fetcher of manifests and logos: https and
// public addresses only, no redirect for a manifest; anywhere over http
// too for local integrations.
func newFetcher() Fetcher {
	return NewManifestFetcher(oauth.NewHTTPFetcher(), oauth.NewLocalHTTPFetcher())
}

// registerHooks wires the worker into the application lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			return i.Start()
		},
		OnStop: func(ctx context.Context) error {
			i.Stop(ctx)
			return nil
		},
	})
}
