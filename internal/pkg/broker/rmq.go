package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/davecgh/go-spew/spew"
	"github.com/gosimple/slug"
	rmq "github.com/rabbitmq/rabbitmq-amqp-go-client/pkg/rabbitmqamqp"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/config"
	"busypeople.tech/server/pkg/types"
)

const defaultReason = "N/A"

type rabbit struct {
	conn *rmq.AmqpConnection
	// connected follows the state of conn.
	connected  atomic.Bool
	logger     *zap.Logger
	mgt        *rmq.AmqpManagement
	runningCtx context.Context
	// routedQueues is this instance's queue of each routed channel.
	routedQueues map[Channel]string
	// bindings holds the binding of each subscribed routed key.
	bindings   map[routedKey]*binding
	routingMtx sync.Mutex
}

type routedKey struct {
	channel Channel
	key     string
}

// binding is a bound routed key: its path, and how many subscriptions
// hold it.
type binding struct {
	path  string
	count int
}

type rabbitPublisher struct {
	// exchange is set for routed channels, whose messages are each
	// addressed to their routing key; empty when the publisher has a
	// fixed address.
	exchange  string
	publisher *rmq.Publisher
	logger    *zap.Logger
}

func newRabbit(ctx, runningCtx context.Context, logger *zap.Logger) (Driver, error) {
	logger = logger.With(zap.String("driver", "rabbitmq"))
	cfg, err := config.Parse[RabbitMQConfig]("RABBIT")
	if err != nil {
		return nil, fmt.Errorf("invalid rabbitMQ configuration: %w", err)
	}

	env := rmq.NewClusterEnvironment(buildRabbitServers(&cfg))

	conn, err := env.NewConnection(ctx)
	if err != nil {
		logger.Error("failed to connect to Rabbit server", zap.Error(err))
		return nil, err
	}

	instance := &rabbit{
		conn:         conn,
		logger:       logger,
		mgt:          conn.Management(),
		runningCtx:   runningCtx,
		routedQueues: make(map[Channel]string),
		bindings:     make(map[routedKey]*binding),
	}
	logger.Info("connected to Rabbit server")
	ConnectionUp.Set(1)
	instance.connected.Store(true)
	instance.watchConnection(runningCtx)
	return instance, nil
}

// Connected implements the Driver interface.
func (r *rabbit) Connected() bool {
	return r.connected.Load()
}

// Stop implements the Driver interface.
func (r *rabbit) Stop(ctx context.Context) {
	if err := r.mgt.Close(ctx); err != nil {
		r.logger.Error("failed to close RabbitMQ management connection", zap.Error(err))
	}

	if err := r.conn.Close(ctx); err != nil {
		r.logger.Error("failed to close connection to Rabbit server", zap.Error(err))
		return
	}
	r.logger.Info("connection to Rabbit server closed")
}

// MakeSender implements the Driver interface.
func (r *rabbit) MakeSender(ctx context.Context, channel Channel) (Sender, error) {
	excName := getExchangeName(channel)
	logger := r.logger.With(
		zap.String("channel", channel.String()),
		zap.String("exchange", excName),
		zap.String("type", channel.GetType().String()),
	)
	var infos *rmq.AmqpExchangeInfo
	var err error
	switch channel.GetType() {
	case ChannelTypeTopic, ChannelTypeRouted:
		infos, err = r.mgt.DeclareExchange(ctx, &rmq.TopicExchangeSpecification{
			Name:         excName,
			IsAutoDelete: false,
		})
	case ChannelTypeFanout:
		infos, err = r.mgt.DeclareExchange(ctx, &rmq.FanOutExchangeSpecification{
			Name:         excName,
			IsAutoDelete: false,
		})
	default:
		err = fmt.Errorf("unsupported channel type: %s", channel.GetType().String())
	}
	if err != nil {
		logger.Error("failed to declare exchange", zap.Error(err))
		return nil, ErrDriver
	}

	logger.Info("exchange declared")

	// Routed messages are each addressed to their routing key, so their
	// publisher has no fixed address.
	var address rmq.ITargetAddress
	exchange := ""
	if channel.GetType() == ChannelTypeRouted {
		exchange = infos.Name()
	} else {
		address = &rmq.ExchangeAddress{Exchange: infos.Name(), Key: excName}
	}
	publisher, err := r.conn.NewPublisher(ctx, address, nil)
	if err != nil {
		logger.Error("failed to create publisher", zap.Error(err))
		return nil, ErrDriver
	}

	logger = logger.With(zap.String("publisher_id", publisher.Id()))
	logger.Info("publisher created")
	return &rabbitPublisher{
		exchange:  exchange,
		publisher: publisher,
		logger:    logger,
	}, nil
}

// Bind implements the Driver interface.
func (r *rabbit) Bind(ctx context.Context, channel Channel, key string) error {
	r.routingMtx.Lock()
	defer r.routingMtx.Unlock()

	rk := routedKey{channel: channel, key: key}
	if b, ok := r.bindings[rk]; ok {
		b.count++
		return nil
	}
	queue, ok := r.routedQueues[channel]
	if !ok {
		return fmt.Errorf("%w: no queue for routed channel %s", ErrDriver, channel)
	}
	path, err := r.mgt.Bind(ctx, &rmq.ExchangeToQueueBindingSpecification{
		SourceExchange:   getExchangeName(channel),
		DestinationQueue: queue,
		BindingKey:       key,
	})
	if err != nil {
		r.logger.Error("failed to bind routing key",
			zap.String("channel", channel.String()), zap.String("key", key), zap.Error(err))
		return ErrDriver
	}
	r.bindings[rk] = &binding{path: path, count: 1}
	return nil
}

// Unbind implements the Driver interface.
func (r *rabbit) Unbind(ctx context.Context, channel Channel, key string) error {
	r.routingMtx.Lock()
	defer r.routingMtx.Unlock()

	rk := routedKey{channel: channel, key: key}
	b, ok := r.bindings[rk]
	if !ok {
		return nil
	}
	if b.count > 1 {
		b.count--
		return nil
	}
	if err := r.mgt.Unbind(ctx, b.path); err != nil {
		r.logger.Error("failed to unbind routing key",
			zap.String("channel", channel.String()), zap.String("key", key), zap.Error(err))
		return ErrDriver
	}
	delete(r.bindings, rk)
	return nil
}

// MakeReceiver implements the Driver interface.
//
//nolint:gocognit,funlen // TODO
func (r *rabbit) MakeReceiver(ctx context.Context, channel Channel) (chan Incoming, error) {
	queueName := getQueueName(channel)
	exchangeName := getExchangeName(channel)
	logger := r.logger.With(
		zap.String("channel", channel.String()),
		zap.String("queue", queueName),
		zap.String("type", channel.GetType().String()),
	)

	var err error

	switch channel.GetType() {
	case ChannelTypeTopic:
		_, err = r.mgt.DeclareQueue(ctx, &rmq.QuorumQueueSpecification{
			AutoExpire: 60000,
			Name:       queueName,
		})
	case ChannelTypeFanout, ChannelTypeRouted:
		_, err = r.mgt.DeclareQueue(ctx, &rmq.ClassicQueueSpecification{
			AutoExpire:   60000,
			IsAutoDelete: true,
			IsExclusive:  true,
			Name:         queueName,
		})
	default:
		err = fmt.Errorf("unsupported channel type: %s", channel.GetType().String())
	}
	if err != nil {
		logger.Error("failed to declare queue", zap.Error(err))
		return nil, ErrDriver
	}

	// A routed queue starts with no binding: keys are bound on demand
	// (see Bind).
	if channel.GetType() == ChannelTypeRouted {
		r.routingMtx.Lock()
		r.routedQueues[channel] = queueName
		r.routingMtx.Unlock()
	} else {
		_, err = r.mgt.Bind(ctx, &rmq.ExchangeToQueueBindingSpecification{
			SourceExchange:   exchangeName,
			DestinationQueue: queueName,
			BindingKey:       "*",
		})
		if err != nil {
			logger.Error("failed to declare binding", zap.Error(err))
			return nil, ErrDriver
		}
	}

	consumer, err := r.conn.NewConsumer(ctx, queueName, nil)
	if err != nil {
		logger.Error("failed to create consumer", zap.Error(err))
		return nil, ErrDriver
	}

	ch := make(chan Incoming, 100)

	go func(runningCtx context.Context, consumer *rmq.Consumer) {
		for {
			deliveryContext, errReceived := consumer.Receive(runningCtx)
			if errors.Is(errReceived, context.Canceled) {
				reason := defaultReason
				if causeErr := context.Cause(runningCtx); causeErr != nil {
					reason = causeErr.Error()
				}
				logger.Info("stopping consumer", zap.String("reason", reason))
				return
			}
			if errReceived != nil {
				logger.Error("consumer receive error", zap.Error(errReceived))
				return
			}

			buf := []byte{}
			for _, part := range deliveryContext.Message().Data {
				buf = append(buf, part...)
			}
			env, errParse := messages.ParseEnvelope(buf)
			if errParse != nil {
				logger.Error("failed to parse envelope", zap.Error(errParse))
				if errDiscard := deliveryContext.Discard(runningCtx, nil); errDiscard != nil {
					logger.Error("failed to discard message", zap.Error(errDiscard))
				}
				continue
			}
			select {
			case <-runningCtx.Done():
				reason := defaultReason
				if causeErr := context.Cause(runningCtx); causeErr != nil {
					reason = causeErr.Error()
				}
				logger.Info("stopping consumer", zap.String("reason", reason))
				if errRequeue := deliveryContext.Requeue(runningCtx); errRequeue != nil {
					logger.Error("failed to requeue message", zap.Error(errRequeue))
				}
			case ch <- &rmqMessage{
				deliveryCtx: deliveryContext,
				env:         env,
				logger:      logger,
				runningCtx:  runningCtx,
			}:
				// Successfully sent the envelope to the channel
			default:
				// TODO: add backoff delay before requeue to avoid tight requeue loops.
				logger.Warn("channel is full, requeuing message")
				if errRequeue := deliveryContext.Requeue(runningCtx); errRequeue != nil {
					logger.Error("failed to requeue message", zap.Error(errRequeue))
				}
			}
		}
	}(r.runningCtx, consumer)

	return ch, nil
}

// Send implements the Sender interface.
func (p *rabbitPublisher) Send(ctx context.Context, env *messages.Envelope) error {
	dat, err := json.Marshal(env)
	if err != nil {
		p.logger.Error("failed to marshal envelope", zap.Error(err))
		return ErrPermanent
	}

	msg := rmq.NewMessage(dat)
	if p.exchange != "" {
		if env.RoutingKey == "" {
			p.logger.Error("routed message without a routing key")
			return ErrPermanent
		}
		if msg, err = rmq.NewMessageWithAddress(dat, &rmq.ExchangeAddress{
			Exchange: p.exchange,
			Key:      env.RoutingKey,
		}); err != nil {
			p.logger.Error("failed to address routed message", zap.Error(err))
			return ErrPermanent
		}
	}

	publishResult, err := p.publisher.Publish(ctx, msg)
	if err != nil {
		p.logger.Error("failed to publish", zap.Error(err))
		return ErrPublish
	}
	switch stateType := publishResult.Outcome.(type) {
	case *rmq.StateAccepted:
		return nil
	case *rmq.StateReleased:
		// On a routed channel, no queue bound to the key just means that
		// no instance or outside tool listens to that workspace right now.
		if p.exchange != "" {
			return nil
		}
		p.logger.Error("message cannot be routed")
	case *rmq.StateRejected:
		reason := defaultReason
		if stateType.Error != nil {
			reason = stateType.Error.Error()
		}
		p.logger.Error("message was rejected", zap.String("reason", reason))
	default:
		p.logger.Error("unknown outcome", zap.String("outcome", spew.Sdump(publishResult.Outcome)))
	}
	return ErrPublish
}

func buildRabbitServers(cfg *RabbitMQConfig) []rmq.Endpoint {
	res := make([]rmq.Endpoint, len(cfg.Servers))
	for i, server := range cfg.Servers {
		res[i] = rmq.Endpoint{
			Address: server,
			Options: &rmq.AmqpConnOptions{
				IdleTimeout: time.Duration(cfg.IdleTimeout) * time.Second,
			},
		}
	}
	return res
}

func getExchangeName(channel Channel) string {
	return "busypeople/" + slug.Make(channel.String())
}

func getQueueName(channel Channel) string {
	switch channel.GetType() {
	case ChannelTypeFanout, ChannelTypeRouted:
		// For fanout and routed exchanges, we use a random queue name to
		// allow multiple instances of the service to receive the same
		// messages.
		return "busypeople/" + types.NewIDV7Random().String() + "/" + slug.Make(channel.String())
	case ChannelTypeTopic:
		// For topic exchanges, we use a fixed queue name to allow only one
		// instance of the service to receive the messages.
		break
	}
	return "busypeople/" + slug.Make(channel.String())
}

type rmqMessage struct {
	deliveryCtx rmq.IDeliveryContext
	env         *messages.Envelope
	logger      *zap.Logger
	runningCtx  context.Context
}

// Ack implements the Incoming interface.
func (m *rmqMessage) Ack() {
	if err := m.deliveryCtx.Accept(m.runningCtx); err != nil {
		m.logger.Warn("failed to accept message", zap.Error(err))
	}
}

// Nack implements the Incoming interface.
func (m *rmqMessage) Nack() {
	if err := m.deliveryCtx.Requeue(m.runningCtx); err != nil {
		m.logger.Warn("failed to requeue message", zap.Error(err))
	}
}

// Envelope implements the Incoming interface.
func (m *rmqMessage) Envelope() *messages.Envelope {
	return m.env
}

// watchConnection follows the state of the connection for the metrics and
// [rabbit.Connected], until ctx is done. The client sends each change while
// holding its own lock, and never closes the channel: it is read for as long
// as the connection lives, even once ctx is done, so closing the connection
// never blocks on it.
func (r *rabbit) watchConnection(ctx context.Context) {
	changes := make(chan *rmq.StateChanged, 8)
	r.conn.NotifyStatusChange(changes)
	go func() {
		for change := range changes {
			if ctx.Err() != nil || change == nil {
				continue
			}
			switch change.To.(type) {
			case *rmq.StateOpen:
				r.connected.Store(true)
				ConnectionUp.Set(1)
				if _, was := change.From.(*rmq.StateReconnecting); was {
					ConnectionReconnectionsTotal.Inc()
				}
			default:
				r.connected.Store(false)
				ConnectionUp.Set(0)
			}
		}
	}()
}
