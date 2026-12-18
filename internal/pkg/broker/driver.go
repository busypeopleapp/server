package broker

import (
	"context"

	"busypeople.tech/server/internal/pkg/broker/messages"
)

// Driver is the interface that all broker drivers must implement.
type Driver interface {
	Stop(ctx context.Context)
	// Connected tells whether the driver is connected to the broker now.
	Connected() bool
	MakeSender(ctx context.Context, channel Channel) (Sender, error)
	MakeReceiver(ctx context.Context, channel Channel) (chan Incoming, error)
	// Bind makes this instance receive the messages of a routed channel
	// that carry the given routing key. Counted: several callers (realtime,
	// the embedded SFU) may bind the same key.
	Bind(ctx context.Context, channel Channel, key string) error
	// Unbind releases one Bind; the last one stops receiving them.
	// Unbinding a key that is not bound is a no-op.
	Unbind(ctx context.Context, channel Channel, key string) error
}

// Sender is the interface for sending messages to broker.
type Sender interface {
	Send(ctx context.Context, message *messages.Envelope) error
}

// Incoming is the interface for incoming messages from the broker.
type Incoming interface {
	Ack()
	Nack()
	Envelope() *messages.Envelope
}
