package geoip

import (
	"context"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

// Broker is the subset of the broker used by the GeoIP module.
type Broker interface {
	// Publish publishes a message to a channel.
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
	// RegisterHandler registers a handler for a message type.
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	// UnregisterHandler unregisters a handler.
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}

// Settings is the subset of the settings used by the GeoIP module.
type Settings interface {
	// GetString retrieves a string setting.
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}

// Storage is the subset of the storages used by the GeoIP module.
type Storage interface {
	// DefaultDriver returns the instance-default storage and its driver.
	DefaultDriver(ctx context.Context) (types.IDV7, storer.Driver, error)
}
