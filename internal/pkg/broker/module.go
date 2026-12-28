// Package broker provides the AMQP1.0 messages broker handling for the BusyPeople application.
package broker

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/health"
	"busypeople.tech/server/pkg/config"
)

var (
	// ErrNoSuchChannel is returned when trying to use a channel that does not exists.
	ErrNoSuchChannel = errors.New("no such channel")
	// ErrPublish is returned when a message cannot be published.
	ErrPublish = errors.New("failed to publish message")
	// ErrPermanent is returned when a message cannot be published permanently.
	ErrPermanent = errors.New("failed to publish message, error is permanent")
	// ErrUnavailable is returned, with [ErrPublish], when a message could not
	// be sent because the broker cannot be reached or cannot take messages
	// now: it says nothing about the message, which can be sent later.
	ErrUnavailable = errors.New("broker is unavailable")
	// ErrDriver is returned when the broker driver error occurs.
	ErrDriver = errors.New("broker driver error")
	// ErrRoutingKey is returned when a message published on a routed
	// channel has no routing key, or one published on another channel has
	// one.
	ErrRoutingKey = errors.New("routing key required on routed channels only")
	// ErrNotRouted is returned when subscribing to a channel that is not
	// routed.
	ErrNotRouted = errors.New("channel is not routed")
	// ErrNotStarted is returned when using the driver before the broker
	// started.
	ErrNotStarted = errors.New("broker is not started")
)

// Instance holds a message broker.
type Instance struct {
	db               db.Handler
	driver           Driver
	handlers         map[Channel]map[messages.Type][]*registeredHandler[any]
	handlersMtx      sync.RWMutex
	logger           *zap.Logger
	outboxTicker     *time.Ticker
	runningCtx       context.Context
	runningCtxCancel context.CancelCauseFunc
	senders          map[Channel]Sender
	sendersMtx       sync.RWMutex
	// handling counts the messages being handled; none is once draining.
	handling    sync.WaitGroup
	handlingMtx sync.Mutex
	draining    bool
	// recorder stores the messages published through the outbox, when set.
	recorder atomic.Pointer[Recorder]
	// backlog is the outbox's last read backlog, for metrics.
	backlog outboxBacklog
}

// Module is the fx module for the broker.
var Module = fx.Module("broker",
	fx.Provide(newConfig),
	fx.Provide(New),
	fx.Invoke(registerHooks),
	health.Register(newHealthCheck),
)

// OutboxOnly makes the process save its messages to the outbox and nothing
// else, for a short-lived process next to the servers (`init`): it does not
// connect to the broker. The servers send its messages, as soon as they are
// committed or once one starts. Consuming the shared queues without every
// handler of the server would lose messages for the handlers it lacks.
func OutboxOnly() fx.Option {
	return fx.Decorate(func(cfg Config) Config {
		cfg.OutboxOnly = true
		return cfg
	})
}

// drainTimeout is how long the messages being handled have to finish when the
// application stops.
const drainTimeout = 2 * time.Second

// DrainOnStop drains the broker when the application stops. Invoke it after
// every module that registers handlers, so that it stops before them.
func DrainOnStop(lc fx.Lifecycle, i *Instance) {
	lc.Append(fx.StopHook(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, drainTimeout)
		defer cancel()
		if err := i.Drain(ctx); err != nil {
			i.logger.Warn("failed to drain the broker", zap.Error(err))
		}
	}))
}

// New creates a new broker instance.
func New(db db.Handler, logger *zap.Logger) *Instance {
	runningCtx, runningCtxCancel := context.WithCancelCause(context.Background())
	return &Instance{
		db:               db,
		handlers:         make(map[Channel]map[messages.Type][]*registeredHandler[any]),
		handlersMtx:      sync.RWMutex{},
		logger:           logger.With(zap.String("component", "message broker")),
		runningCtx:       runningCtx,
		runningCtxCancel: runningCtxCancel,
		senders:          make(map[Channel]Sender),
		sendersMtx:       sync.RWMutex{},
	}
}

// Start starts the broker on a driver: its senders and receivers, then the
// outbox processor, which runs until [Instance.Stop].
func (b *Instance) Start(ctx context.Context, driver Driver, cfg Config) error {
	b.driver = driver
	if err := b.createSenders(ctx); err != nil {
		return err
	}
	if err := b.createReceivers(ctx); err != nil {
		return err
	}
	b.startOutbox(b.runningCtx, cfg)
	return nil
}

// Stop stops the broker and its driver.
func (b *Instance) Stop(ctx context.Context) {
	b.logger.Info("stopping broker")
	b.UnregisterHandlers()
	b.runningCtxCancel(errors.New("broker is stopping"))
	if b.outboxTicker != nil {
		b.outboxTicker.Stop()
	}
	b.driver.Stop(ctx)
}

// newConfig parses the broker configuration from the environment.
func newConfig() (Config, error) {
	return config.Parse[Config]("BROKER")
}

// registerHooks wires the broker driver and outbox into the application lifecycle.
func registerHooks(lc fx.Lifecycle, instance *Instance, cfg Config) {
	if cfg.OutboxOnly {
		return
	}
	lc.Append(fx.Hook{
		OnStart: func(ctx context.Context) error {
			var driver Driver
			var err error
			switch cfg.Driver {
			case "rabbitmq":
				driver, err = newRabbit(ctx, instance.runningCtx, instance.logger)
			case "servicebus":
				driver, err = newServiceBus(ctx, instance.runningCtx, instance.logger)
			default:
				return fmt.Errorf("unknown broker driver: %s", cfg.Driver)
			}
			if err != nil {
				return fmt.Errorf("failed to create broker driver: %w", err)
			}
			return instance.Start(ctx, driver, cfg)
		},

		OnStop: func(ctx context.Context) error {
			instance.Stop(ctx)
			return nil
		},
	})
}
