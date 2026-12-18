package sfu

import (
	"context"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// Settings reads the instance settings of calls.
type Settings interface {
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}

// Broker delivers the chat events of the workspaces that have rooms here,
// and tells the API of the devices lost for good.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
	Subscribe(ctx context.Context, channel broker.Channel, key string) error
	Unsubscribe(ctx context.Context, channel broker.Channel, key string) error
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}
