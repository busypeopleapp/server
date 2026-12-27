package callbots

import (
	"context"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/pkg/types"
)

// Chats lets bots in calls, and tells them what these are about.
type Chats interface {
	RequireEnabled(ctx context.Context, workspace types.IDV7) error
	CallsOfBot(ctx context.Context, workspace, user types.IDV7) ([]chats.BotCall, error)
	CallOfBot(ctx context.Context, workspace, id, user types.IDV7) (chats.BotCall, error)
	JoinCallAsBot(ctx context.Context, p chats.JoinBotParams) (chats.CallAccess, chats.BotCall, error)
	LeaveCallAsBot(ctx context.Context, workspace, id, user types.IDV7) error
	RefuseCallAsBot(ctx context.Context, p chats.RefuseBotParams) error
}
