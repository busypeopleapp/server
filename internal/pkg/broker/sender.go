package broker

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/rest/middlewares/requestid"
	"busypeople.tech/server/pkg/types"
)

// PublishOptions holds the options for publishing a message.
type PublishOptions struct {
	correlationID types.NullIDV7
	immediate     bool
	logger        *zap.Logger
	routingKey    string
	tx            pgx.Tx
}

// PublishOption is a functional option for configuring a publish operation.
type PublishOption func(*PublishOptions) error

// WithCorrelationID sets the correlation ID for the message being published.
// If not provided, it will be guessed from context.
func WithCorrelationID(correlationID types.IDV7) PublishOption {
	return func(opts *PublishOptions) error {
		opts.correlationID = types.NewNullIDV7FromIDV7(&correlationID)
		opts.logger = opts.logger.With(
			zap.String("correlation_id", correlationID.String()),
		)
		return nil
	}
}

// WithTX sets the transaction to use for outbox insertion.
func WithTX(tx pgx.Tx) PublishOption {
	return func(opts *PublishOptions) error {
		opts.tx = tx
		return nil
	}
}

// WithImmediate sets the message to be published immediately with no outbox.
// Only use this option if you are sure that the message should not be saved
// to the outbox and needs to be IMMEDIATELY published to the channel.
func WithImmediate() PublishOption {
	return func(opts *PublishOptions) error {
		opts.immediate = true
		opts.logger = opts.logger.With(
			zap.Bool("immediate", true),
		)
		return nil
	}
}

// WithRoutingKey sets the routing key of a message published on a routed
// channel (see [ChannelTypeRouted]): the workspace the message is about.
// Required on routed channels, refused on the others.
func WithRoutingKey(key string) PublishOption {
	return func(opts *PublishOptions) error {
		if key == "" {
			return ErrRoutingKey
		}
		opts.routingKey = key
		opts.logger = opts.logger.With(
			zap.String("routing_key", key),
		)
		return nil
	}
}

// Recorder stores what it needs of a message as it is saved to the outbox,
// in the same transaction: tx, nil when the message has none. Its error
// fails the publication.
type Recorder func(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error

// SetRecorder sets the recorder of the messages saved to the outbox
// (realtime keeps the live changes its clients catch up on). Messages
// published with [WithImmediate] are not recorded.
func (b *Instance) SetRecorder(r Recorder) {
	b.recorder.Store(&r)
}

// Publish publishes a message to the specified channel.
//
// By default the message is saved to the outbox, in the transaction given
// with [WithTX] if any, and sent by the outbox processor. To send it right
// after that transaction commits, pass its id to [Instance.Flush].
func (b *Instance) Publish(
	ctx context.Context,
	channel Channel,
	message messages.Message,
	options ...PublishOption,
) (types.IDV7, error) {
	opts := &PublishOptions{
		logger: b.logger.With(
			zap.String("channel", channel.String()),
			zap.String("message_type", message.GetType().String()),
		),
	}
	for _, opt := range options {
		if err := opt(opts); err != nil {
			return types.IDV7{}, fmt.Errorf("%w: failed to apply publish option: %w", ErrPublish, err)
		}
	}

	if (channel.GetType() == ChannelTypeRouted) != (opts.routingKey != "") {
		return types.IDV7{}, fmt.Errorf("%w: %w on channel %s", ErrPublish, ErrRoutingKey, channel)
	}

	if !opts.correlationID.Valid {
		corrID := requestid.Get(ctx, true)
		if !corrID.Zero() {
			opts.correlationID = types.NewNullIDV7FromIDV7(&corrID)
		}
	}

	env, err := messages.NewEnvelope(
		channel.String(),
		message,
		opts.correlationID,
	)
	if err != nil {
		return types.IDV7{}, fmt.Errorf("%w: failed to create envelope: %w", ErrPublish, err)
	}
	env.RoutingKey = opts.routingKey

	var txs []pgx.Tx
	if opts.tx != nil {
		txs = append(txs, opts.tx)
	}

	if !opts.immediate {
		if err = b.record(ctx, opts.tx, env); err != nil {
			return types.IDV7{}, fmt.Errorf("%w: failed to record: %w", ErrPublish, err)
		}
		if err = b.SaveToOutbox(ctx, env, channel.GetPriority(), txs...); err != nil {
			return types.IDV7{}, fmt.Errorf("%w: failed to save to outbox: %w", ErrPublish, err)
		}
	} else if err = b.doPublish(ctx, env, opts.logger); err != nil {
		return types.IDV7{}, fmt.Errorf("%w: failed to save to publish message: %w", ErrPublish, err)
	} else {
		OutboxSentTotal.Inc(env.Channel, "immediate")
	}

	return env.ID, nil
}

// RegisterSender registers a sender for a specific channel.
func (b *Instance) RegisterSender(channel Channel, sdr Sender) error {
	b.sendersMtx.Lock()
	defer b.sendersMtx.Unlock()

	if _, exists := b.senders[channel]; exists {
		return fmt.Errorf("sender for channel %s already registered", channel)
	}
	b.senders[channel] = sdr
	return nil
}

// record hands a message to the recorder, if one is set.
func (b *Instance) record(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	r := b.recorder.Load()
	if r == nil {
		return nil
	}
	return (*r)(ctx, tx, env)
}

func (b *Instance) doPublish(ctx context.Context, env *messages.Envelope, logger *zap.Logger) error {
	b.sendersMtx.RLock()
	defer b.sendersMtx.RUnlock()

	if !Channel(env.Channel).IsValid() {
		return ErrInvalidChannel
	}
	sender, ok := b.senders[Channel(env.Channel)]
	if !ok {
		logger.Error("channel has no sender")
		return ErrPermanent
	}
	return sender.Send(ctx, env)
}

func (b *Instance) createSenders(ctx context.Context) error {
	for _, channel := range ChannelValues() {
		ch, err := b.driver.MakeSender(ctx, channel)
		if err != nil {
			return fmt.Errorf("failed to create sender for channel %s: %w", channel, err)
		}
		if err = b.RegisterSender(channel, ch); err != nil {
			return fmt.Errorf("failed to register sender for channel %s: %w", channel, err)
		}
	}
	return nil
}
