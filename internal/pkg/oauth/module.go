// Package oauth is the OAuth 2.1 authorization server of the workspaces'
// protected resources (the MCP server first), which register with
// [RegisterResource]: clients (dynamic registration and client metadata
// documents), the authorization requests the user approves, the grants and
// their tokens, and the history of the calls made with them. See
// README.md.
package oauth

import (
	"context"
	"errors"
	"sync"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/plans"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// errStopping is the cause attached to runningCtx when the module shuts
// down.
var errStopping = errors.New("oauth is stopping")

const (
	cleanerInterval     = time.Hour
	cleanerBatchTimeout = 55 * time.Minute
)

// Module is the fx module for the oauth.
var Module = fx.Module("oauth",
	fx.Provide(fx.Annotate(
		New,
		fx.From(
			new(*plans.Instance),
			new(*settings.Instance),
			new(*users.Instance),
			new(*workspaces.Instance),
			new(*workspacesettings.Instance),
		),
	)),
	fx.Provide(newFetcher),
	fx.Invoke(registerHooks),
)

// Instance is the authorization server.
type Instance struct {
	plans             Plans
	settings          Settings
	users             Users
	workspaces        Workspaces
	workspaceSettings WorkspaceSettings
	fetcher           Fetcher
	cache             cachestore.Storer
	db                db.Handler
	logger            *zap.Logger
	runningCtx        context.Context
	runningCtxCancel  context.CancelCauseFunc
	cleanerTicker     *time.Ticker
	// logoQueue holds the clients whose logo is due a fetch, for the logo
	// workers; logoPending, the ones queued or being fetched.
	logoQueue   chan types.IDV7
	logoPending sync.Map
}

// New creates the authorization server. Bridged (fx.From) params come first
// so the annotation maps them positionally.
func New(
	p Plans,
	s Settings,
	u Users,
	w Workspaces,
	ws WorkspaceSettings,
	fetcher Fetcher,
	cache cachestore.Storer,
	handler db.Handler,
	logger *zap.Logger,
) *Instance {
	runningCtx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		plans:             p,
		settings:          s,
		users:             u,
		workspaces:        w,
		workspaceSettings: ws,
		fetcher:           fetcher,
		cache:             cache,
		db:                handler,
		logger:            log.ComponentLogger(logger, "oauth"),
		runningCtx:        runningCtx,
		runningCtxCancel:  cancel,
		logoQueue:         make(chan types.IDV7, logoQueueSize),
	}
}

// newFetcher provides the fetcher of client metadata documents and logos.
func newFetcher() Fetcher {
	return NewHTTPFetcher()
}

// registerHooks wires the cleaner and the logo workers into the
// application lifecycle.
func registerHooks(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.Hook{
		OnStart: func(_ context.Context) error {
			i.startCleaner()
			i.startLogoWorkers()
			return nil
		},
		OnStop: func(ctx context.Context) error {
			i.stopCleaner(ctx)
			return nil
		},
	})
}
