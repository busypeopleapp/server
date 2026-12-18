package projectevents

import (
	"context"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/types"
)

// Broker is the subset of the broker used to publish live project events.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
}
