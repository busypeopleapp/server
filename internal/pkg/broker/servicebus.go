package broker

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Azure/azure-sdk-for-go/sdk/azcore"
	"github.com/Azure/azure-sdk-for-go/sdk/azidentity"
	"github.com/Azure/azure-sdk-for-go/sdk/messaging/azservicebus"
	"github.com/Azure/azure-sdk-for-go/sdk/messaging/azservicebus/admin"
	"github.com/Azure/go-amqp"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/config"
)

const (
	// ServiceBusSharedSubscription is the subscription every instance
	// receives from on a topic channel: each message goes to one of them.
	ServiceBusSharedSubscription = "busypeople"
	// ServiceBusMaxBodySize is the largest envelope the driver sends. The
	// Standard tier caps a message at 256 KiB, its headers included.
	ServiceBusMaxBodySize = 240 << 10
	// ServiceBusLockDuration is how long a received message stays locked
	// to its receiver; the driver renews the lock every half of it until
	// the message is settled.
	ServiceBusLockDuration = time.Minute
	// ServiceBusNoKey is the Subject the default rule of a routed
	// subscription matches: never a routing key.
	ServiceBusNoKey = "busypeople:none"
	// ServiceBusProbeInterval is how often the driver checks it reaches
	// the namespace, for [ServiceBus.Connected].
	ServiceBusProbeInterval = 30 * time.Second
)

// ServiceBus is the Azure Service Bus broker driver. Each channel is a
// topic; topic channels share one subscription, fanout and routed
// channels have one subscription per instance (routed ones filtered on
// the routing key, carried as the message's Subject).
type ServiceBus struct {
	admin  ServiceBusAdmin
	client ServiceBusClient
	cfg    ServiceBusConfig
	// instance names this instance's own subscriptions.
	instance   string
	logger     *zap.Logger
	runningCtx context.Context

	// state is the connection state: unknown, up or down.
	state atomic.Int32
	// onReconnect is called when the state goes from down to up.
	onReconnect atomic.Pointer[func()]

	mtx       sync.Mutex
	senders   []ServiceBusSender
	receivers []ServiceBusReceiver
	// own is this instance's subscription of each fanout or routed
	// channel, deleted on stop.
	own map[Channel]string
	// bindings counts the subscriptions of each routed key.
	bindings map[routedKey]int
}

// ServiceBusSDKClient adapts *azservicebus.Client to [ServiceBusClient].
type ServiceBusSDKClient struct {
	client *azservicebus.Client
}

// NewServiceBus creates the Service Bus driver on its clients. instance
// names this instance's own subscriptions (at most 50 characters: see
// [ServiceBusInstanceName]). Receivers stop when runningCtx is done.
func NewServiceBus(
	cfg ServiceBusConfig,
	client ServiceBusClient,
	adm ServiceBusAdmin,
	instance string,
	runningCtx context.Context, //nolint:revive // the broker's running context, as for the RabbitMQ driver
	logger *zap.Logger,
) *ServiceBus {
	return &ServiceBus{
		admin:      adm,
		client:     client,
		cfg:        cfg,
		instance:   instance,
		logger:     logger.With(zap.String("driver", "servicebus"), zap.String("instance", instance)),
		runningCtx: runningCtx,
		own:        make(map[Channel]string),
		bindings:   make(map[routedKey]int),
	}
}

// NewServiceBusSDKClient adapts a Service Bus client to the driver.
func NewServiceBusSDKClient(client *azservicebus.Client) *ServiceBusSDKClient {
	return &ServiceBusSDKClient{client: client}
}

// ServiceBusInstanceName is the name of this process's own subscriptions:
// the override when given, else its hostname (cut to 36 characters) and a
// random suffix, unique to the process.
func ServiceBusInstanceName(override string) string {
	if override != "" {
		return override
	}
	host, _ := os.Hostname()
	host = strings.Trim(serviceBusUnsafe.ReplaceAllString(strings.ToLower(host), "-"), "-.")
	if len(host) > 36 {
		host = strings.Trim(host[:36], "-.")
	}
	if host == "" {
		host = "instance"
	}
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return host + "-" + hex.EncodeToString(b)
}

// ServiceBusTopicName is the topic of a channel.
func ServiceBusTopicName(channel Channel) string {
	return getExchangeName(channel)
}

// ServiceBusRuleName is the name of the rule of a routing key: the key
// itself when it is a valid rule name (a workspace id is), else its hash.
func ServiceBusRuleName(key string) string {
	if serviceBusRuleKey.MatchString(key) {
		return "k-" + key
	}
	sum := sha256.Sum256([]byte(key))
	return "h-" + hex.EncodeToString(sum[:])[:40]
}

// Connected implements the Driver interface: whether the last call to
// Service Bus (a send, a receive, a rule change or the periodic probe)
// worked.
func (sb *ServiceBus) Connected() bool {
	return sb.state.Load() == serviceBusUp
}

// OnReconnect implements the Driver interface. Without any send, the probe
// and the receivers find out that Service Bus is back.
func (sb *ServiceBus) OnReconnect(fn func()) {
	sb.onReconnect.Store(&fn)
}

// Probe checks the namespace answers, which [ServiceBus.Connected]
// follows.
func (sb *ServiceBus) Probe(ctx context.Context) error {
	_, err := sb.admin.GetNamespaceProperties(ctx, nil)
	sb.record(err)
	return err
}

// MakeSender implements the Driver interface.
func (sb *ServiceBus) MakeSender(ctx context.Context, channel Channel) (Sender, error) {
	topic := ServiceBusTopicName(channel)
	logger := sb.logger.With(zap.String("channel", channel.String()), zap.String("topic", topic))
	if err := sb.ensureTopic(ctx, topic); err != nil {
		logger.Error("failed to create topic", zap.Error(err))
		return nil, ErrDriver
	}
	sender, err := sb.client.NewSender(topic)
	if err != nil {
		logger.Error("failed to create sender", zap.Error(err))
		return nil, ErrDriver
	}
	sb.mtx.Lock()
	sb.senders = append(sb.senders, sender)
	sb.mtx.Unlock()
	logger.Info("sender created")
	return &serviceBusSender{
		sender: sender,
		routed: channel.GetType() == ChannelTypeRouted,
		logger: logger,
		record: sb.record,
	}, nil
}

// MakeReceiver implements the Driver interface.
func (sb *ServiceBus) MakeReceiver(ctx context.Context, channel Channel) (chan Incoming, error) {
	topic := ServiceBusTopicName(channel)
	subscription, props := sb.subscriptionOf(channel)
	logger := sb.logger.With(
		zap.String("channel", channel.String()),
		zap.String("topic", topic),
		zap.String("subscription", subscription),
	)
	if err := sb.ensureTopic(ctx, topic); err != nil {
		logger.Error("failed to create topic", zap.Error(err))
		return nil, ErrDriver
	}
	_, err := sb.admin.CreateSubscription(ctx, topic, subscription,
		&admin.CreateSubscriptionOptions{Properties: props})
	if err != nil && !isServiceBusStatus(err, http.StatusConflict) {
		logger.Error("failed to create subscription", zap.Error(err))
		return nil, ErrDriver
	}
	receiver, err := sb.client.NewReceiverForSubscription(topic, subscription)
	if err != nil {
		logger.Error("failed to create receiver", zap.Error(err))
		return nil, ErrDriver
	}
	sb.mtx.Lock()
	sb.receivers = append(sb.receivers, receiver)
	if channel.GetType() != ChannelTypeTopic {
		sb.own[channel] = subscription
	}
	sb.mtx.Unlock()

	ch := make(chan Incoming, 100)
	go sb.receive(receiver, ch, logger)
	logger.Info("receiver created")
	return ch, nil
}

// Bind implements the Driver interface: a correlation filter on the
// message's Subject, the routing key.
func (sb *ServiceBus) Bind(ctx context.Context, channel Channel, key string) error {
	sb.mtx.Lock()
	defer sb.mtx.Unlock()

	rk := routedKey{channel: channel, key: key}
	if n := sb.bindings[rk]; n > 0 {
		sb.bindings[rk] = n + 1
		return nil
	}
	subscription, ok := sb.own[channel]
	if !ok || channel.GetType() != ChannelTypeRouted {
		return fmt.Errorf("%w: no subscription for routed channel %s", ErrDriver, channel)
	}
	_, err := sb.admin.CreateRule(ctx, ServiceBusTopicName(channel), subscription, &admin.CreateRuleOptions{
		Name:   new(ServiceBusRuleName(key)),
		Filter: &admin.CorrelationFilter{Subject: new(key)},
	})
	if err != nil && !isServiceBusStatus(err, http.StatusConflict) {
		sb.record(err)
		sb.logger.Error("failed to bind routing key",
			zap.String("channel", channel.String()), zap.String("key", key), zap.Error(err))
		return ErrDriver
	}
	sb.record(nil)
	sb.bindings[rk] = 1
	return nil
}

// Unbind implements the Driver interface.
func (sb *ServiceBus) Unbind(ctx context.Context, channel Channel, key string) error {
	sb.mtx.Lock()
	defer sb.mtx.Unlock()

	rk := routedKey{channel: channel, key: key}
	n := sb.bindings[rk]
	switch {
	case n == 0:
		return nil
	case n > 1:
		sb.bindings[rk] = n - 1
		return nil
	}
	_, err := sb.admin.DeleteRule(ctx, ServiceBusTopicName(channel), sb.own[channel], ServiceBusRuleName(key), nil)
	if err != nil && !isServiceBusStatus(err, http.StatusNotFound) {
		sb.record(err)
		sb.logger.Error("failed to unbind routing key",
			zap.String("channel", channel.String()), zap.String("key", key), zap.Error(err))
		return ErrDriver
	}
	sb.record(nil)
	delete(sb.bindings, rk)
	return nil
}

// Stop implements the Driver interface: it closes the receivers and
// senders, deletes this instance's own subscriptions (they would expire
// after 5 idle minutes anyway) and closes the client.
func (sb *ServiceBus) Stop(ctx context.Context) {
	sb.mtx.Lock()
	defer sb.mtx.Unlock()
	for _, r := range sb.receivers {
		if err := r.Close(ctx); err != nil {
			sb.logger.Warn("failed to close receiver", zap.Error(err))
		}
	}
	for _, s := range sb.senders {
		if err := s.Close(ctx); err != nil {
			sb.logger.Warn("failed to close sender", zap.Error(err))
		}
	}
	for channel, subscription := range sb.own {
		_, err := sb.admin.DeleteSubscription(ctx, ServiceBusTopicName(channel), subscription, nil)
		if err != nil && !isServiceBusStatus(err, http.StatusNotFound) {
			sb.logger.Warn("failed to delete subscription",
				zap.String("channel", channel.String()), zap.String("subscription", subscription), zap.Error(err))
		}
	}
	if err := sb.client.Close(ctx); err != nil {
		sb.logger.Error("failed to close Service Bus client", zap.Error(err))
	}
	sb.state.Store(serviceBusUnknown)
	ConnectionUp.Set(0)
	sb.logger.Info("Service Bus client closed")
}

// NewSender implements [ServiceBusClient].
func (c *ServiceBusSDKClient) NewSender(topic string) (ServiceBusSender, error) {
	s, err := c.client.NewSender(topic, nil)
	if err != nil {
		return nil, err //nolint:wrapcheck // the driver logs it
	}
	return s, nil
}

// NewReceiverForSubscription implements [ServiceBusClient]: a peek-lock
// receiver.
func (c *ServiceBusSDKClient) NewReceiverForSubscription(topic, subscription string) (ServiceBusReceiver, error) {
	r, err := c.client.NewReceiverForSubscription(topic, subscription, &azservicebus.ReceiverOptions{
		ReceiveMode: azservicebus.ReceiveModePeekLock,
	})
	if err != nil {
		return nil, err //nolint:wrapcheck // the driver logs it
	}
	return r, nil
}

// Close implements [ServiceBusClient].
func (c *ServiceBusSDKClient) Close(ctx context.Context) error {
	return c.client.Close(ctx) //nolint:wrapcheck // the driver logs it
}

const (
	serviceBusUnknown int32 = iota
	serviceBusUp
	serviceBusDown
)

const (
	// serviceBusAutoDeleteOnIdle is the idle time after which Service Bus
	// deletes an instance's own subscription: the minimum it allows.
	serviceBusAutoDeleteOnIdle = "PT5M"
	// serviceBusReceiveBatch is the most messages taken at once.
	serviceBusReceiveBatch = 10
	// serviceBusSettleTimeout bounds settling a message, which may run
	// once the broker stopped.
	serviceBusSettleTimeout = 10 * time.Second
	// serviceBusMaxBackoff is the longest wait between failed receives.
	serviceBusMaxBackoff = 30 * time.Second
)

var (
	// serviceBusUnsafe matches what a subscription name cannot hold.
	serviceBusUnsafe = regexp.MustCompile(`[^a-z0-9._-]+`)
	// serviceBusRuleKey matches the routing keys usable as rule names.
	serviceBusRuleKey = regexp.MustCompile(`^[A-Za-z0-9._-]{1,48}$`)
	// serviceBusName matches a valid subscription name.
	serviceBusName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$`)
)

// serviceBusSender sends the envelopes of a channel to its topic.
type serviceBusSender struct {
	sender ServiceBusSender
	routed bool
	logger *zap.Logger
	record func(error)
}

// serviceBusMessage is a received message, locked until settled.
type serviceBusMessage struct {
	receiver ServiceBusReceiver
	msg      *azservicebus.ReceivedMessage
	env      *messages.Envelope
	logger   *zap.Logger
	settled  chan struct{}
	once     sync.Once
}

// newServiceBus creates the driver from the environment, with
// azidentity's default credential, checks it reaches the namespace, and
// probes it until runningCtx is done.
func newServiceBus(ctx, runningCtx context.Context, logger *zap.Logger) (Driver, error) {
	cfg, err := config.Parse[ServiceBusConfig]("SERVICEBUS")
	if err != nil {
		return nil, fmt.Errorf("invalid Service Bus configuration: %w", err)
	}
	if cfg.InstanceID != "" && !serviceBusName.MatchString(cfg.InstanceID) {
		return nil, fmt.Errorf(
			"invalid Service Bus configuration: SERVICEBUS_INSTANCE_ID %q is not a subscription name",
			cfg.InstanceID,
		)
	}
	cred, err := azidentity.NewDefaultAzureCredential(nil)
	if err != nil {
		return nil, fmt.Errorf("failed to get an Azure credential: %w", err)
	}
	client, err := azservicebus.NewClient(cfg.Namespace, cred, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create the Service Bus client: %w", err)
	}
	adm, err := admin.NewClient(cfg.Namespace, cred, nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create the Service Bus admin client: %w", err)
	}
	sb := NewServiceBus(cfg, NewServiceBusSDKClient(client), adm, ServiceBusInstanceName(cfg.InstanceID),
		runningCtx, logger)
	if err = sb.Probe(ctx); err != nil {
		sb.logger.Error("failed to reach Service Bus", zap.Error(err))
		return nil, fmt.Errorf("failed to reach Service Bus namespace %s: %w", cfg.Namespace, err)
	}
	sb.logger.Info("connected to Service Bus", zap.String("namespace", cfg.Namespace))
	go sb.watch(runningCtx)
	return sb, nil
}

// Send implements the Sender interface.
func (s *serviceBusSender) Send(ctx context.Context, env *messages.Envelope) error {
	dat, err := json.Marshal(env)
	if err != nil {
		s.logger.Error("failed to marshal envelope", zap.Error(err))
		return ErrPermanent
	}
	if len(dat) > ServiceBusMaxBodySize {
		s.logger.Error("message too large for Service Bus",
			zap.String("message_id", env.ID.String()), zap.String("message_type", string(env.Type)),
			zap.Int("size", len(dat)), zap.Int("max", ServiceBusMaxBodySize))
		return fmt.Errorf("%w: %d bytes, over %d", ErrPermanent, len(dat), ServiceBusMaxBodySize)
	}
	msg := &azservicebus.Message{
		Body:        dat,
		ContentType: new("application/json"),
		MessageID:   new(env.ID.String()),
	}
	if s.routed {
		if env.RoutingKey == "" {
			s.logger.Error("routed message without a routing key")
			return ErrPermanent
		}
		msg.Subject = new(env.RoutingKey)
	}
	if err = s.sender.SendMessage(ctx, msg, nil); err != nil {
		s.logger.Error("failed to publish", zap.Error(err))
		return s.sendError(err)
	}
	s.record(nil)
	return nil
}

// sendError is the [Sender] error of a failed send. Service Bus answers when
// it refuses the message, or when the topic alone cannot take any: that does
// not make it disconnected, which would hold back the other channels.
func (s *serviceBusSender) sendError(err error) error {
	switch {
	case errors.Is(err, azservicebus.ErrMessageTooLarge), isMessageRefusal(err):
		s.record(nil)
		return ErrPublish
	case hasCondition(err,
		amqp.ErrCondNotFound,
		amqp.ErrCondResourceDeleted,
		amqp.ErrCondResourceLimitExceeded,
		"com.microsoft:entity-disabled",
	):
		s.record(nil)
	default:
		s.record(err)
	}
	return errUnavailable
}

// Ack implements the Incoming interface: it completes the message.
func (m *serviceBusMessage) Ack() {
	m.settle("complete", func(ctx context.Context) error {
		return m.receiver.CompleteMessage(ctx, m.msg, nil) //nolint:wrapcheck // logged by settle
	})
}

// Nack implements the Incoming interface: it abandons the message, which
// Service Bus delivers again (and dead-letters past its max delivery
// count).
func (m *serviceBusMessage) Nack() {
	m.settle("abandon", func(ctx context.Context) error {
		return m.receiver.AbandonMessage(ctx, m.msg, nil) //nolint:wrapcheck // logged by settle
	})
}

// Envelope implements the Incoming interface.
func (m *serviceBusMessage) Envelope() *messages.Envelope {
	return m.env
}

// subscriptionOf is the subscription of a channel on this instance, and
// how to create it.
func (sb *ServiceBus) subscriptionOf(channel Channel) (string, *admin.SubscriptionProperties) {
	props := &admin.SubscriptionProperties{
		LockDuration:     new(isoDuration(ServiceBusLockDuration)),
		MaxDeliveryCount: new(sb.cfg.MaxDeliveryCount),
	}
	switch channel.GetType() {
	case ChannelTypeFanout:
		props.AutoDeleteOnIdle = new(serviceBusAutoDeleteOnIdle)
		return sb.instance, props
	case ChannelTypeRouted:
		props.AutoDeleteOnIdle = new(serviceBusAutoDeleteOnIdle)
		// No message until a key is bound: the default rule matches
		// nothing. A correlation filter, not a false (SQL) one: SQL
		// filters cost throttling credit on every message of the topic.
		props.DefaultRule = &admin.RuleProperties{
			Name:   "$Default",
			Filter: &admin.CorrelationFilter{Subject: new(ServiceBusNoKey)},
		}
		return sb.instance, props
	case ChannelTypeTopic:
	}
	return ServiceBusSharedSubscription, props
}

// ensureTopic creates a topic, unless it exists.
func (sb *ServiceBus) ensureTopic(ctx context.Context, topic string) error {
	_, err := sb.admin.CreateTopic(ctx, topic, nil)
	if err != nil && !isServiceBusStatus(err, http.StatusConflict) {
		sb.record(err)
		return err //nolint:wrapcheck // logged by the caller
	}
	sb.record(nil)
	return nil
}

// receive takes the messages of a subscription to ch until the broker
// stops. A message that is not an envelope is dead-lettered.
func (sb *ServiceBus) receive(receiver ServiceBusReceiver, ch chan Incoming, logger *zap.Logger) {
	ctx := sb.runningCtx
	backoff := time.Second
	for {
		received, err := receiver.ReceiveMessages(ctx, serviceBusReceiveBatch, nil)
		if ctx.Err() != nil {
			sb.abandonAll(receiver, received, logger)
			logger.Info("stopping receiver", zap.String("reason", stopReason(ctx)))
			return
		}
		if err != nil {
			sb.record(err)
			logger.Warn("failed to receive messages", zap.Error(err), zap.Duration("retry_in", backoff))
			select {
			case <-ctx.Done():
			case <-time.After(backoff):
			}
			backoff = min(2*backoff, serviceBusMaxBackoff)
			continue
		}
		sb.record(nil)
		backoff = time.Second
		for idx, msg := range received {
			env, errParse := messages.ParseEnvelope(msg.Body)
			if errParse != nil {
				logger.Error("failed to parse envelope, dead-lettering it", zap.Error(errParse))
				settleCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), serviceBusSettleTimeout)
				if errDL := receiver.DeadLetterMessage(settleCtx, msg, &azservicebus.DeadLetterOptions{
					Reason:           new("unparseable envelope"),
					ErrorDescription: new(errParse.Error()),
				}); errDL != nil {
					logger.Error("failed to dead-letter message", zap.Error(errDL))
				}
				cancel()
				continue
			}
			in := &serviceBusMessage{
				receiver: receiver,
				msg:      msg,
				env:      env,
				logger:   logger,
				settled:  make(chan struct{}),
			}
			go in.renew()
			select {
			case <-ctx.Done():
				in.Nack()
				sb.abandonAll(receiver, received[idx+1:], logger)
				logger.Info("stopping receiver", zap.String("reason", stopReason(ctx)))
				return
			case ch <- in:
			}
		}
	}
}

// abandonAll gives back messages taken but not handed over.
func (sb *ServiceBus) abandonAll(
	receiver ServiceBusReceiver,
	msgs []*azservicebus.ReceivedMessage,
	logger *zap.Logger,
) {
	for _, msg := range msgs {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(sb.runningCtx), serviceBusSettleTimeout)
		if err := receiver.AbandonMessage(ctx, msg, nil); err != nil {
			logger.Warn("failed to abandon message", zap.Error(err))
		}
		cancel()
	}
}

// watch probes the namespace until ctx is done.
func (sb *ServiceBus) watch(ctx context.Context) {
	ticker := time.NewTicker(ServiceBusProbeInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			probeCtx, cancel := context.WithTimeout(ctx, ServiceBusProbeInterval/2)
			if err := sb.Probe(probeCtx); err != nil && ctx.Err() == nil {
				sb.logger.Warn("Service Bus probe failed", zap.Error(err))
			}
			cancel()
		}
	}
}

// record follows the outcome of a call to Service Bus for Connected and
// the connection metrics. A cancelled call tells nothing.
func (sb *ServiceBus) record(err error) {
	if errors.Is(err, context.Canceled) {
		return
	}
	if err != nil {
		sb.state.Store(serviceBusDown)
		ConnectionUp.Set(0)
		return
	}
	if sb.state.Swap(serviceBusUp) == serviceBusDown {
		ConnectionReconnectionsTotal.Inc()
		if fn := sb.onReconnect.Load(); fn != nil {
			(*fn)()
		}
	}
	ConnectionUp.Set(1)
}

// renew keeps the message locked until it is settled. A renewal that
// fails (the lock is lost) is logged: Service Bus will deliver the message
// again, and its handlers run twice.
func (m *serviceBusMessage) renew() {
	ticker := time.NewTicker(ServiceBusLockDuration / 2)
	defer ticker.Stop()
	for {
		select {
		case <-m.settled:
			return
		case <-ticker.C:
			ctx, cancel := context.WithTimeout(context.Background(), serviceBusSettleTimeout)
			err := m.receiver.RenewMessageLock(ctx, m.msg, nil)
			cancel()
			if err != nil {
				m.logger.Warn("failed to renew message lock, it will be delivered again", zap.Error(err))
				return
			}
		}
	}
}

// settle completes or abandons the message, once.
func (m *serviceBusMessage) settle(action string, fn func(ctx context.Context) error) {
	m.once.Do(func() {
		close(m.settled)
		ctx, cancel := context.WithTimeout(context.Background(), serviceBusSettleTimeout)
		defer cancel()
		if err := fn(ctx); err != nil {
			m.logger.Warn("failed to settle message", zap.String("action", action), zap.Error(err))
		}
	})
}

// isServiceBusStatus tells an admin error of the given HTTP status: 409
// for an entity that exists, 404 for one that does not.
func isServiceBusStatus(err error, status int) bool {
	var re *azcore.ResponseError
	return errors.As(err, &re) && re.StatusCode == status
}

// isoDuration writes a duration as ISO 8601, as Service Bus takes them.
func isoDuration(d time.Duration) string {
	return fmt.Sprintf("PT%dS", int64(d/time.Second))
}

// stopReason is why the broker's running context ended.
func stopReason(ctx context.Context) string {
	if cause := context.Cause(ctx); cause != nil {
		return cause.Error()
	}
	return defaultReason
}
