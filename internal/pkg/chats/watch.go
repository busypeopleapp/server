package chats

import (
	"context"
	"slices"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// CheckWatch tells whether a user may watch a chat's events on their
// socket (`chat.watch`): the readers of its messages, see [Instance.Messages].
// It is the realtime watch checker.
func (i *Instance) CheckWatch(ctx context.Context, user, workspace, chat types.IDV7) error {
	if err := i.RequireEnabled(ctx, workspace); err != nil {
		return err
	}
	_, err := i.requireReader(ctx, workspace, chat, Actor{User: user})
	return err
}

// deliverToWatchers sends a chat-wide event to the local sockets watching
// the chat without being members (`members`, who got it already). It checks
// first that they may still read it: members stop watching (they get events
// as members), and so do those banned since; a chat no longer a public
// channel, or deleted, drops all its watchers, who get that last change.
// Watchers are best effort: a failure is logged, never redelivered.
func (i *Instance) deliverToWatchers(
	ctx context.Context,
	msg *messages.ChatEvent,
	members []types.IDV7,
	frame realtime.Frame,
) {
	ws, chat := msg.WorkspaceID, msg.ChatID
	watchers := i.realtime.Watchers(ws, chat)
	if len(watchers) == 0 {
		return
	}
	if joined := slices.DeleteFunc(slices.Clone(watchers), func(u types.IDV7) bool {
		return !slices.Contains(members, u)
	}); len(joined) > 0 {
		i.realtime.Unwatch(ws, chat, joined)
	}
	others := slices.DeleteFunc(watchers, func(u types.IDV7) bool { return slices.Contains(members, u) })
	if len(others) == 0 {
		return
	}
	q := i.db.Read().GetRepository()
	row, err := q.SelectChat(ctx, &repository.SelectChatParams{Workspace: ws, ID: chat})
	if err != nil && !db.IsErrNotFound(err) {
		i.logger.Warn("failed to load a watched chat", zap.Error(err))
		return
	}
	if err != nil || !isPublicChannel(new(chatFromDB(&row.Chat))) {
		if msg.EventType == EventChatUpdated || msg.EventType == EventChatDeleted {
			i.realtime.SendToWatchers(ws, chat, others, frame)
		}
		i.realtime.Unwatch(ws, chat, nil)
		return
	}
	allowed := others[:0]
	var banned []types.IDV7
	for _, u := range others {
		isBanned, banErr := q.IsChatBanned(ctx, &repository.IsChatBannedParams{Workspace: ws, Chat: chat, UserID: u})
		if banErr != nil {
			i.logger.Warn("failed to check a watcher's ban", zap.Error(banErr))
			return
		}
		if isBanned {
			banned = append(banned, u)
		} else {
			allowed = append(allowed, u)
		}
	}
	if len(banned) > 0 {
		i.realtime.Unwatch(ws, chat, banned)
	}
	if len(allowed) > 0 {
		i.realtime.SendToWatchers(ws, chat, allowed, frame)
	}
}
