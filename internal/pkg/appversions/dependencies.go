package appversions

import (
	"context"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/settings"
)

// Settings reads the minimum versions the instance's admins set.
type Settings interface {
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}

// Broker tells when a setting changed, on any server of the instance.
type Broker interface {
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}
