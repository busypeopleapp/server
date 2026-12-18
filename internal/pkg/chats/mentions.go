package chats

import (
	"context"
	"errors"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// UnreadMentions counts a user's unread mentions across the chats of a
// workspace, as [Instance.Sync] counts each chat's (up to 100 a chat),
// muted chats left out: 0 when the workspace has no chats. One query.
func (i *Instance) UnreadMentions(ctx context.Context, workspace, user types.IDV7) (int64, error) {
	if err := i.RequireEnabled(ctx, workspace); errors.Is(err, ErrDisabled) {
		return 0, nil
	} else if err != nil {
		return 0, err
	}
	withPrivate, err := i.privateEnabled(ctx, workspace)
	if err != nil {
		return 0, err
	}
	n, err := i.db.Read().GetRepository().CountUnreadMentions(ctx, &repository.CountUnreadMentionsParams{
		Workspace: workspace, UserID: user, WithPrivate: withPrivate,
	})
	if err != nil {
		i.logger.Warn("failed to count unread mentions", zap.Error(err))
		return 0, db.Error(err)
	}
	return n, nil
}
