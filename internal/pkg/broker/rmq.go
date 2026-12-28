package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math/rand/v2"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Azure/go-amqp"
	"github.com/davecgh/go-spew/spew"
	"github.com/gosimple/slug"
	rmq "github.com/rabbitmq/rabbitmq-amqp-go-client/pkg/rabbitmqamqp"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/config"
	"busypeople.tech/server/pkg/types"
)

const defaultReason = "N/A"

const (
	// rabbitMinReconnectWait is the wait before the first attempt to connect
	// again; it doubles after each one, up to rabbitMaxReconnectWait.
	rabbitMinReconnectWait = time.Second
	rabbitMaxReconnectWait = 30 * time.Second
	// rabbitConnectTimeout bounds connecting, and setting up the connection.
	rabbitConnectTimeout = 15 * time.Second
	// rabbitCloseTimeout bounds closing a connection that is not used any
	// more.
	rabbitCloseTimeout = 5 * time.Second
	// rabbitLinkGrace is how long after a consumer failed its connection, if
	// still open, is closed.
	rabbitLinkGrace = time.Second
)

// rabbit is the RabbitMQ driver. It connects again by itself when the
// connection is lost, and sets up everything again on the new one: the
// client's own recovery gives up after a few attempts, and does not declare
// again the shared queues, which expire when nothing consumes them.
type rabbit struct {
	env        *rmq.Environment
	logger     *zap.Logger
	runningCtx context.Context
	conn       atomic.Pointer[rmq.AmqpConnection]
	// connected tells whether conn is open and set up.
	connected atomic.Bool
	// onReconnect is called when the driver is connected again.
	onReconnect atomic.Pointer[func()]

	// mtx is held while setting up or changing what follows.
	mtx       sync.Mutex
	senders   []*rabbitPublisher
	receivers map[Channel]*rabbitReceiver
	// bindings holds the binding of each subscribed routed key.
	bindings map[routedKey]*binding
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
	driver  *rabbit
	channel Channel
	// exchange is set for routed channels, whose messages are each
	// addressed to their routing key; empty when the publisher has a
	// fixed address.
	exchange string
	logger   *zap.Logger
	// publisher is made again with each connection.
	publisher atomic.Pointer[rmq.Publisher]
}

// rabbitReceiver receives the messages of a channel. Its queue is declared,
// and its consumer made, with each connection.
type rabbitReceiver struct {
	channel Channel
	ch      chan Incoming
	queue   string
}

// RabbitSendError is the [Sender] error of a failed publication: the broker
// is unavailable when the connection, or the publisher's link, was closed or
// the wait was interrupted, unless the broker closed it because of the
// message; else the message was refused. open tells whether the connection is
// still open.
func RabbitSendError(err error, open bool) error {
	if isMessageRefusal(err) {
		return ErrPublish
	}
	if !open || isRabbitClosed(err) ||
		errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		// How the client tells that the context ended while the broker
		// accepted no message.
		hasCondition(err, amqp.ErrCondTransferLimitExceeded) {
		return errUnavailable
	}
	return ErrPublish
}

func newRabbit(ctx, runningCtx context.Context, logger *zap.Logger) (Driver, error) {
	logger = logger.With(zap.String("driver", "rabbitmq"))
	cfg, err := config.Parse[RabbitMQConfig]("RABBIT")
	if err != nil {
		return nil, fmt.Errorf("invalid rabbitMQ configuration: %w", err)
	}

	r := &rabbit{
		env:        rmq.NewClusterEnvironment(buildRabbitServers(&cfg)),
		logger:     logger,
		runningCtx: runningCtx,
		receivers:  make(map[Channel]*rabbitReceiver),
		bindings:   make(map[routedKey]*binding),
	}
	conn, err := r.env.NewConnection(ctx)
	if err != nil {
		logger.Error("failed to connect to Rabbit server", zap.Error(err))
		return nil, err
	}
	logger.Info("connected to Rabbit server")
	r.use(conn)
	return r, nil
}

// Connected implements the Driver interface.
func (r *rabbit) Connected() bool {
	return r.connected.Load()
}

// OnReconnect implements the Driver interface.
func (r *rabbit) OnReconnect(fn func()) {
	r.onReconnect.Store(&fn)
}

// Stop implements the Driver interface. The running context is done by then,
// so the driver does not connect again.
func (r *rabbit) Stop(ctx context.Context) {
	r.mtx.Lock()
	defer r.mtx.Unlock()
	if err := r.conn.Load().Close(ctx); err != nil {
		r.logger.Error("failed to close connection to Rabbit server", zap.Error(err))
		return
	}
	r.logger.Info("connection to Rabbit server closed")
}

// MakeSender implements the Driver interface.
func (r *rabbit) MakeSender(ctx context.Context, channel Channel) (Sender, error) {
	r.mtx.Lock()
	defer r.mtx.Unlock()

	exchange := getExchangeName(channel)
	p := &rabbitPublisher{
		driver:  r,
		channel: channel,
		logger: r.logger.With(
			zap.String("channel", channel.String()),
			zap.String("exchange", exchange),
			zap.String("type", channel.GetType().String()),
		),
	}
	if channel.GetType() == ChannelTypeRouted {
		p.exchange = exchange
	}
	if err := r.setUpSender(ctx, r.conn.Load(), p); err != nil {
		p.logger.Error("failed to create publisher", zap.Error(err))
		return nil, ErrDriver
	}
	r.senders = append(r.senders, p)
	return p, nil
}

// Bind implements the Driver interface.
func (r *rabbit) Bind(ctx context.Context, channel Channel, key string) error {
	r.mtx.Lock()
	defer r.mtx.Unlock()

	rk := routedKey{channel: channel, key: key}
	if b, ok := r.bindings[rk]; ok {
		b.count++
		return nil
	}
	rcv, ok := r.receivers[channel]
	if !ok || channel.GetType() != ChannelTypeRouted {
		return fmt.Errorf("%w: no queue for routed channel %s", ErrDriver, channel)
	}
	path, err := bindRabbitQueue(ctx, r.conn.Load(), rcv, key)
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
	r.mtx.Lock()
	defer r.mtx.Unlock()

	rk := routedKey{channel: channel, key: key}
	b, ok := r.bindings[rk]
	if !ok {
		return nil
	}
	if b.count > 1 {
		b.count--
		return nil
	}
	// The queue goes away with its connection: once that is lost, not
	// binding the key again is enough.
	if r.Connected() {
		if err := r.conn.Load().Management().Unbind(ctx, b.path); err != nil && r.isOpen() {
			r.logger.Error("failed to unbind routing key",
				zap.String("channel", channel.String()), zap.String("key", key), zap.Error(err))
			return ErrDriver
		}
	}
	delete(r.bindings, rk)
	return nil
}

// MakeReceiver implements the Driver interface.
func (r *rabbit) MakeReceiver(ctx context.Context, channel Channel) (chan Incoming, error) {
	r.mtx.Lock()
	defer r.mtx.Unlock()

	rcv := &rabbitReceiver{channel: channel, ch: make(chan Incoming, 100)}
	if err := r.setUpReceiver(ctx, r.conn.Load(), rcv); err != nil {
		r.logger.Error("failed to create receiver", zap.String("channel", channel.String()), zap.Error(err))
		return nil, ErrDriver
	}
	r.receivers[channel] = rcv
	return rcv.ch, nil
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

	conn := p.driver.conn.Load()
	publishResult, err := p.publisher.Load().Publish(ctx, msg)
	if err != nil {
		p.logger.Error("failed to publish", zap.Error(err))
		open := p.driver.isOpen()
		if open && isRabbitClosed(err) {
			p.driver.linkFailed(conn)
		}
		return RabbitSendError(err, open)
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

// isOpen tells whether the current connection is open.
func (r *rabbit) isOpen() bool {
	_, open := r.conn.Load().State().(*rmq.StateOpen)
	return open
}

// use makes conn, which is set up, the current connection, and connects again
// when it is lost.
func (r *rabbit) use(conn *rmq.AmqpConnection) {
	// The client sends each change while holding its own lock: the channel
	// has room for them all, so that it never blocks.
	changes := make(chan *rmq.StateChanged, 8)
	conn.NotifyStatusChange(changes)
	r.conn.Store(conn)
	r.connected.Store(true)
	ConnectionUp.Set(1)
	go func() {
		// Closed before the client could tell it.
		_, closed := conn.State().(*rmq.StateClosed)
		for !closed {
			change := <-changes
			_, closed = change.To.(*rmq.StateClosed)
		}
		r.connected.Store(false)
		ConnectionUp.Set(0)
		if r.runningCtx.Err() == nil {
			r.logger.Warn("connection to Rabbit server lost")
			r.reconnect()
		}
	}()
}

// reconnect connects again, for as long as it takes or until the broker
// stops.
func (r *rabbit) reconnect() {
	wait := rabbitMinReconnectWait
	for {
		select {
		case <-r.runningCtx.Done():
			return
		// Not all the instances at once.
		case <-time.After(wait + rand.N(wait/2)): //nolint:gosec // a jitter, not a secret
		}
		err := r.connect()
		if err == nil {
			return
		}
		wait = min(2*wait, rabbitMaxReconnectWait)
		r.logger.Warn("failed to connect again to Rabbit server", zap.Error(err), zap.Duration("retry_in", wait))
	}
}

// connect opens a connection and sets up on it the senders, the receivers
// and the bindings. The driver is connected only once they all are: a message
// sent before the queues are back would be refused.
func (r *rabbit) connect() error {
	ctx, cancel := context.WithTimeout(r.runningCtx, rabbitConnectTimeout)
	defer cancel()
	conn, err := r.env.NewConnection(ctx)
	if err != nil {
		return err
	}

	r.mtx.Lock()
	defer r.mtx.Unlock()
	if err = r.setUp(ctx, conn); err != nil {
		closeRabbit(conn)
		return err
	}
	closeRabbit(r.conn.Load())
	r.use(conn)
	ConnectionReconnectionsTotal.Inc()
	r.logger.Info("connected again to Rabbit server")
	if fn := r.onReconnect.Load(); fn != nil {
		(*fn)()
	}
	return nil
}

// setUp sets up a new connection.
func (r *rabbit) setUp(ctx context.Context, conn *rmq.AmqpConnection) error {
	for _, p := range r.senders {
		if err := r.setUpSender(ctx, conn, p); err != nil {
			return fmt.Errorf("failed to create the publisher of channel %s: %w", p.channel, err)
		}
	}
	for _, rcv := range r.receivers {
		if err := r.setUpReceiver(ctx, conn, rcv); err != nil {
			return fmt.Errorf("failed to create the receiver of channel %s: %w", rcv.channel, err)
		}
	}
	return ctx.Err()
}

// setUpSender declares the exchange of a sender and makes its publisher.
func (r *rabbit) setUpSender(ctx context.Context, conn *rmq.AmqpConnection, p *rabbitPublisher) error {
	exchange := getExchangeName(p.channel)
	var spec rmq.IExchangeSpecification
	switch p.channel.GetType() {
	case ChannelTypeTopic, ChannelTypeRouted:
		spec = &rmq.TopicExchangeSpecification{Name: exchange}
	case ChannelTypeFanout:
		spec = &rmq.FanOutExchangeSpecification{Name: exchange}
	default:
		return fmt.Errorf("unsupported channel type: %s", p.channel.GetType())
	}
	if _, err := conn.Management().DeclareExchange(ctx, spec); err != nil {
		return fmt.Errorf("failed to declare exchange: %w", err)
	}

	// Routed messages are each addressed to their routing key, so their
	// publisher has no fixed address.
	var address rmq.ITargetAddress
	if p.exchange == "" {
		address = &rmq.ExchangeAddress{Exchange: exchange, Key: exchange}
	}
	publisher, err := conn.NewPublisher(ctx, address, nil)
	if err != nil {
		return fmt.Errorf("failed to create publisher: %w", err)
	}
	p.publisher.Store(publisher)
	p.logger.Info("publisher created", zap.String("publisher_id", publisher.Id()))
	return nil
}

// linkFailed closes a connection that is still open while one of its links
// failed (the broker closed it, or its queue or exchange was deleted), so that
// everything is set up again on a new one.
func (r *rabbit) linkFailed(conn *rmq.AmqpConnection) {
	if r.runningCtx.Err() != nil || r.conn.Load() != conn || !r.isOpen() {
		return
	}
	r.logger.Warn("a link to Rabbit server failed, reconnecting")
	closeRabbit(conn)
}

// setUpReceiver declares the queue of a receiver, binds it and starts
// receiving from it. The queue that instances do not share is a new one each
// time: the broker may still hold the previous one for a connection it does
// not know is lost.
func (r *rabbit) setUpReceiver(ctx context.Context, conn *rmq.AmqpConnection, rcv *rabbitReceiver) error {
	rcv.queue = getQueueName(rcv.channel)
	var spec rmq.IQueueSpecification
	switch rcv.channel.GetType() {
	case ChannelTypeTopic:
		spec = &rmq.QuorumQueueSpecification{
			AutoExpire: 60000,
			Name:       rcv.queue,
		}
	case ChannelTypeFanout, ChannelTypeRouted:
		spec = &rmq.ClassicQueueSpecification{
			AutoExpire:   60000,
			IsAutoDelete: true,
			IsExclusive:  true,
			Name:         rcv.queue,
		}
	default:
		return fmt.Errorf("unsupported channel type: %s", rcv.channel.GetType())
	}
	if _, err := conn.Management().DeclareQueue(ctx, spec); err != nil {
		return fmt.Errorf("failed to declare queue: %w", err)
	}
	if err := r.bindReceiver(ctx, conn, rcv); err != nil {
		return err
	}
	consumer, err := conn.NewConsumer(ctx, rcv.queue, nil)
	if err != nil {
		return fmt.Errorf("failed to create consumer: %w", err)
	}
	logger := r.logger.With(
		zap.String("channel", rcv.channel.String()),
		zap.String("queue", rcv.queue),
		zap.String("type", rcv.channel.GetType().String()),
	)
	logger.Info("consumer created")
	go func() {
		if !r.receive(consumer, rcv.ch, logger) {
			return
		}
		// Mostly, the connection is lost, which its state tells soon.
		time.Sleep(rabbitLinkGrace)
		r.linkFailed(conn)
	}()
	return nil
}

// bindReceiver binds the queue of a receiver: a routed one to the keys
// subscribed so far, as keys are bound on demand (see Bind).
func (r *rabbit) bindReceiver(ctx context.Context, conn *rmq.AmqpConnection, rcv *rabbitReceiver) error {
	if rcv.channel.GetType() != ChannelTypeRouted {
		_, err := bindRabbitQueue(ctx, conn, rcv, "*")
		return err
	}
	for rk, b := range r.bindings {
		if rk.channel != rcv.channel {
			continue
		}
		path, err := bindRabbitQueue(ctx, conn, rcv, rk.key)
		if err != nil {
			return err
		}
		b.path = path
	}
	return nil
}

// receive hands over the messages of a consumer until it fails (true), or the
// broker stops (false).
func (r *rabbit) receive(consumer *rmq.Consumer, ch chan<- Incoming, logger *zap.Logger) bool {
	for {
		delivery, err := consumer.Receive(r.runningCtx)
		if r.runningCtx.Err() != nil {
			logger.Info("stopping consumer", zap.String("reason", stopReason(r.runningCtx)))
			if err == nil {
				requeueRabbit(r.runningCtx, delivery, logger)
			}
			return false
		}
		if err != nil {
			logger.Error("consumer receive error", zap.Error(err))
			return true
		}

		env, err := messages.ParseEnvelope(delivery.Message().GetData())
		if err != nil {
			logger.Error("failed to parse envelope", zap.Error(err))
			if errDiscard := delivery.Discard(r.runningCtx, nil); errDiscard != nil {
				logger.Error("failed to discard message", zap.Error(errDiscard))
			}
			continue
		}
		select {
		case ch <- &rmqMessage{
			deliveryCtx: delivery,
			env:         env,
			logger:      logger,
			runningCtx:  r.runningCtx,
		}:
		default:
			// TODO: add backoff delay before requeue to avoid tight requeue loops.
			logger.Warn("channel is full, requeuing message")
			requeueRabbit(r.runningCtx, delivery, logger)
		}
	}
}

// requeueRabbit gives back a message that was not handed over.
func requeueRabbit(ctx context.Context, delivery rmq.IDeliveryContext, logger *zap.Logger) {
	if err := delivery.Requeue(ctx); err != nil {
		logger.Error("failed to requeue message", zap.Error(err))
	}
}

// bindRabbitQueue binds the queue of a receiver to a key of its exchange, and
// returns the path of the binding.
func bindRabbitQueue(
	ctx context.Context,
	conn *rmq.AmqpConnection,
	rcv *rabbitReceiver,
	key string,
) (string, error) {
	path, err := conn.Management().Bind(ctx, &rmq.ExchangeToQueueBindingSpecification{
		SourceExchange:   getExchangeName(rcv.channel),
		DestinationQueue: rcv.queue,
		BindingKey:       key,
	})
	if err != nil {
		return "", fmt.Errorf("failed to bind queue: %w", err)
	}
	return path, nil
}

// closeRabbit closes a connection that is lost or could not be set up.
func closeRabbit(conn *rmq.AmqpConnection) {
	ctx, cancel := context.WithTimeout(context.Background(), rabbitCloseTimeout)
	defer cancel()
	_ = conn.Close(ctx)
}

// isRabbitClosed tells whether an error is that of a closed connection,
// session or link.
func isRabbitClosed(err error) bool {
	var (
		connErr    *amqp.ConnError
		sessionErr *amqp.SessionError
		linkErr    *amqp.LinkError
	)
	return errors.As(err, &connErr) || errors.As(err, &sessionErr) || errors.As(err, &linkErr)
}

func buildRabbitServers(cfg *RabbitMQConfig) []rmq.Endpoint {
	res := make([]rmq.Endpoint, len(cfg.Servers))
	for i, server := range cfg.Servers {
		res[i] = rmq.Endpoint{
			Address: server,
			Options: &rmq.AmqpConnOptions{
				IdleTimeout: time.Duration(cfg.IdleTimeout) * time.Second,
				// The driver connects again by itself.
				RecoveryConfiguration:   &rmq.RecoveryConfiguration{ActiveRecovery: false},
				TopologyRecoveryOptions: rmq.TopologyRecoveryDisabled,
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
