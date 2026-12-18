package e2ee

import (
	"context"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/pkg/types"
)

// WorkspacePolicy is what workspaces decide about key backups: whether
// their private chats can be restored from them, and how strong master
// passwords must be. The chats handler implements it.
type WorkspacePolicy interface {
	RecoveryEnabled(ctx context.Context, workspace types.IDV7) (bool, error)
	MasterPasswordMinEntropy(ctx context.Context, workspace types.IDV7) (int64, error)
}

// Broker is the subset of the broker used to announce identity changes.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
}
