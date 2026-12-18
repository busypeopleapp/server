package broker

import (
	"context"
	"fmt"
)

// Subscribe makes this instance receive the messages of a routed channel
// that carry `key` (a workspace id). Subscriptions are counted: each
// Subscribe needs its Unsubscribe, and the key stays bound while any caller
// (realtime, the embedded SFU) holds it.
func (b *Instance) Subscribe(ctx context.Context, channel Channel, key string) error {
	if err := b.checkRouted(channel, key); err != nil {
		return err
	}
	if err := b.driver.Bind(ctx, channel, key); err != nil {
		return fmt.Errorf("failed to subscribe to %s on channel %s: %w", key, channel, err)
	}
	return nil
}

// Unsubscribe stops receiving the messages of a routed channel that carry
// `key`, releasing one Subscribe. Unsubscribing a key that is not
// subscribed is a no-op.
func (b *Instance) Unsubscribe(ctx context.Context, channel Channel, key string) error {
	if err := b.checkRouted(channel, key); err != nil {
		return err
	}
	if err := b.driver.Unbind(ctx, channel, key); err != nil {
		return fmt.Errorf("failed to unsubscribe from %s on channel %s: %w", key, channel, err)
	}
	return nil
}

func (b *Instance) checkRouted(channel Channel, key string) error {
	if channel.GetType() != ChannelTypeRouted {
		return fmt.Errorf("%w: %s", ErrNotRouted, channel)
	}
	if key == "" {
		return ErrRoutingKey
	}
	if b.driver == nil {
		return ErrNotStarted
	}
	return nil
}
