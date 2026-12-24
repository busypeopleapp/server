package callnodes

import (
	"context"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/settings"
	"busypeople.tech/server/pkg/types"
)

// AdminLogs records the changes of nodes and keys.
type AdminLogs interface {
	Create(ctx context.Context, params adminlogs.CreateParams, tx ...pgx.Tx) (*adminlogs.AdminLog, error)
}

// Broker carries the changes of nodes and keys between the API instances,
// the events of the calls to the nodes, and theirs to the calls.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
	RegisterHandler(name string, channel broker.Channel, msgType messages.Type, handler broker.MessageHandler) error
	Subscribe(ctx context.Context, channel broker.Channel, key string) error
	UnregisterHandler(name string, channel broker.Channel, msgType messages.Type)
	Unsubscribe(ctx context.Context, channel broker.Channel, key string) error
}

// Settings gives the TURN secret an instance admin set, and what the nodes
// are configured with.
type Settings interface {
	GetBool(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (bool, error)
	GetString(ctx context.Context, category, key settings.Key, forceRefresh ...bool) (string, error)
}
