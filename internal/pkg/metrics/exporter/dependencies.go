package exporter

import (
	"context"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/settings"
)

// Settings reads the metrics settings.
type Settings interface {
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}

// Broker tells when settings change.
type Broker interface {
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
}
