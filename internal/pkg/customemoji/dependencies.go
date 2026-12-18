package customemoji

import (
	"context"
	"io"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/files"
	"busypeople.tech/server/internal/pkg/notifications"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Files stores the images of emoji and deletes those of deleted ones.
type Files interface {
	CreateEmoji(ctx context.Context, workspace, uploader types.IDV7, body io.Reader) (*files.File, error)
	DeleteFiles(ctx context.Context, ids ...types.IDV7)
}

// Workspaces tells who administers a workspace.
type Workspaces interface {
	IsAdmin(ctx context.Context, workspace types.IDV7, user types.IDV7, tx ...pgx.Tx) (bool, error)
}

// Settings reads whether a workspace lets its members add emoji.
type Settings interface {
	Bool(ctx context.Context, workspace types.IDV7, key workspacesettings.Key) (bool, error)
}

// Broker tells the workspace's sockets an emoji was added or deleted.
type Broker interface {
	Publish(
		ctx context.Context,
		channel broker.Channel,
		message messages.Message,
		options ...broker.PublishOption,
	) (types.IDV7, error)
}

// Notifications tells a member an admin deleted their emoji.
type Notifications interface {
	Notify(ctx context.Context, tx pgx.Tx, params notifications.NotifyParams) ([]types.IDV7, error)
	RegisterDescriber(kind string, d notifications.Describer)
}

// Reactions removes the reactions with a deleted emoji: chats from their
// messages, documents from the comments of pages and tasks.
type Reactions interface {
	RemoveEmojiReactions(ctx context.Context, tx pgx.Tx, workspace types.IDV7, reaction string) error
}
