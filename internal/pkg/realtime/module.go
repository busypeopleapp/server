// Package realtime keeps the clients' WebSocket connections and delivers
// live events (chat, projects, presence) to them.
package realtime

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	"github.com/redis/go-redis/v9"
	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// UnsubscribeGrace is how long an instance keeps receiving a workspace's
// events after its last local socket for that workspace closed, so a
// reconnect does not churn broker bindings.
const UnsubscribeGrace = 60 * time.Second

// ErrDisabled is returned when realtime is disabled: the cache store
// (Redis), which holds tickets and presence and relays frames, is.
var ErrDisabled = errors.New("realtime is disabled")

// Module is the fx module for realtime.
var Module = fx.Module("realtime",
	fx.Provide(fx.Annotate(
		newWithHooks,
		fx.From(new(*broker.Instance), new(*workspaces.Instance)),
	)),
)

// Instance holds the sockets connected to this server instance.
type Instance struct {
	// id tells this instance's relayed frames apart.
	id        types.IDV7
	broker    Broker
	db        db.Handler
	logger    *zap.Logger
	keyPrefix string
	redis     Redis
	pubsub    PubSub
	// disabled is set on start when the cache store is: no socket opens,
	// everyone reads as offline, nothing is relayed.
	disabled   bool
	workspaces Workspaces

	frameHandlersMtx sync.RWMutex
	frameHandlers    map[string]ClientFrameHandler

	runningCtx    context.Context
	runningCancel context.CancelCauseFunc

	// clients are indexed by user and by workspace.
	clientsMtx  sync.RWMutex
	byUser      map[types.IDV7]map[*client]struct{}
	byWorkspace map[types.IDV7]map[*client]struct{}
	// byWatch indexes the sockets watching a chat they are not a member
	// of, under clientsMtx too; each socket lists its own in `watched`.
	byWatch map[watchKey]map[*client]struct{}
	// byIntegration indexes the integrations' sockets, under clientsMtx
	// too: they are in no other index, so no member frame reaches them.
	byIntegration map[types.IDV7]map[*client]struct{}

	watchCheckMtx sync.RWMutex
	watchCheck    WatchChecker

	integrationCheckMtx sync.RWMutex
	integrationCheck    IntegrationChecker

	changesReaderMtx sync.RWMutex
	changesReader    ChangesReader

	// subs counts the local sockets of each workspace; unsubTimers holds
	// the pending unsubscriptions of workspaces that dropped to zero.
	subsMtx     sync.Mutex
	subs        map[types.IDV7]int
	unsubTimers map[types.IDV7]*time.Timer
}

// New creates a realtime handler. Bridged (fx.From) params come first so
// the annotation maps them positionally. `keyPrefix` prefixes its Redis
// keys; `pubsub` receives the frames other instances relay.
func New(
	brk Broker,
	ws Workspaces,
	handler db.Handler,
	rdb Redis,
	pubsub PubSub,
	keyPrefix string,
	logger *zap.Logger,
) *Instance {
	ctx, cancel := context.WithCancelCause(context.Background())
	return &Instance{
		id:            types.NewIDV7Random(),
		pubsub:        pubsub,
		frameHandlers: map[string]ClientFrameHandler{},
		broker:        brk,
		db:            handler,
		logger:        log.ComponentLogger(logger, "realtime"),
		keyPrefix:     keyPrefix,
		redis:         rdb,
		workspaces:    ws,
		runningCtx:    ctx,
		runningCancel: cancel,
		byUser:        map[types.IDV7]map[*client]struct{}{},
		byWorkspace:   map[types.IDV7]map[*client]struct{}{},
		byWatch:       map[watchKey]map[*client]struct{}{},
		byIntegration: map[types.IDV7]map[*client]struct{}{},
		subs:          map[types.IDV7]int{},
		unsubTimers:   map[types.IDV7]*time.Timer{},
	}
}

// Enabled tells whether realtime runs: it needs the cache store (Redis).
// Clients read it from the public settings to tell an instance without
// realtime from a socket that dropped.
func (i *Instance) Enabled() bool {
	return !i.disabled
}

// Start registers the broker handlers and starts the presence sweeper.
func (i *Instance) Start() error {
	if i.disabled {
		i.logger.Info("realtime is disabled: the cache store is")
		return nil
	}
	if err := i.registerHandlers(); err != nil {
		return err
	}
	go i.runSweeper()
	go i.runRelay(i.pubsub.Channel())
	return nil
}

// Stop closes every local socket, waiting up to [closeWait] for their close
// frames to be sent, and stops the background work.
func (i *Instance) Stop() {
	i.runningCancel(errors.New("realtime is stopping"))
	if i.disabled {
		return
	}
	i.unregisterHandlers()
	i.clientsMtx.RLock()
	var all []*client
	for _, index := range []map[types.IDV7]map[*client]struct{}{i.byUser, i.byIntegration} {
		for _, set := range index {
			for c := range set {
				all = append(all, c)
			}
		}
	}
	i.clientsMtx.RUnlock()
	for _, c := range all {
		c.close(closeGoingAway, reasonServerStopping)
	}
	// The write loops send the close frames.
	timeout := time.After(closeWait)
waiting:
	for _, c := range all {
		select {
		case <-c.written:
		case <-timeout:
			break waiting
		}
	}
	if err := i.pubsub.Close(); err != nil {
		i.logger.Warn("failed to close the relay subscription", zap.Error(err))
	}
}

// newWithHooks builds the instance and registers its hooks. Bridged
// (fx.From) params come first so the annotation maps them positionally.
func newWithHooks(
	brk Broker,
	ws Workspaces,
	lc fx.Lifecycle,
	handler db.Handler,
	store *cachestore.Store,
	logger *zap.Logger,
) *Instance {
	// The store connects to Redis in its own start hook, which runs before
	// this one: its client is only taken then.
	i := New(brk, ws, handler, nil, nopPubSub{ch: make(chan *redis.Message)}, "", logger)
	registerHooks(lc, i, store)
	return i
}

func registerHooks(lc fx.Lifecycle, i *Instance, store *cachestore.Store) {
	lc.Append(fx.Hook{
		OnStart: func(context.Context) error {
			i.useStore(store)
			if err := i.Start(); err != nil {
				return err
			}
			i.startMetrics()
			return nil
		},
		OnStop: func(context.Context) error {
			i.Stop()
			return nil
		},
	})
}

// useStore takes the cache store's Redis client, its key prefix and a
// relay subscription, once the store started. Presence, tickets and the
// relay need Redis: without it, realtime is disabled.
func (i *Instance) useStore(store *cachestore.Store) {
	if store.Client == nil {
		i.disabled = true
		return
	}
	i.redis = store.Client
	i.keyPrefix = store.Key("realtime")
	if sub, ok := store.Client.(redis.UniversalClient); ok {
		// No connection until the first workspace subscription.
		i.pubsub = sub.Subscribe(context.Background())
	}
}

func (i *Instance) key(parts ...string) string {
	return strings.Join(append([]string{i.keyPrefix}, parts...), ":")
}
