package chats

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/emoji"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrInvalidEmoji is returned for a reaction that is neither one
	// Unicode emoji nor `:shortcode:` of a custom emoji of the workspace.
	ErrInvalidEmoji = errors.New("invalid emoji")
	// ErrTooManyReactions is returned when a message would have more than
	// [emoji.MaxReactions] distinct emoji.
	ErrTooManyReactions = errors.New("too many distinct reactions")
)

// Event types of reactions.
const (
	EventReactionAdded   = "reaction.added"
	EventReactionRemoved = "reaction.removed"
)

// Reaction is an emoji on a message and who reacted with it, earliest
// first.
type Reaction struct {
	Emoji string       `json:"emoji"`
	Users []types.IDV7 `json:"users"`
}

// reactionEventData is the data of reaction events.
type reactionEventData struct {
	Message    types.IDV7  `json:"message"`
	ThreadRoot *types.IDV7 `json:"thread_root,omitempty"`
	User       types.IDV7  `json:"user"`
	Emoji      string      `json:"emoji"`
}

// AddReaction adds the actor's reaction to a message: one Unicode emoji,
// or `:shortcode:` of a custom emoji of the workspace, not deleted.
// Reacting twice with the same emoji does nothing.
func (i *Instance) AddReaction(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	reaction string,
	actor Actor,
	tx ...pgx.Tx,
) error {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return err
	}
	shortcode, custom := emoji.Custom(reaction)
	if !custom && !emoji.Valid(reaction) {
		return ErrInvalidEmoji
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if custom {
		live, shareErr := o.shareCustomEmoji(ctx, workspace, shortcode)
		if shareErr != nil {
			return shareErr
		}
		if !live {
			return ErrInvalidEmoji
		}
	}
	c, row, err := i.lockOnMessage(ctx, o, workspace, chat, message, actor)
	if err != nil {
		return err
	}

	// Private chats keep reactions inside the encrypted messages.
	if c.Visibility == repository.ChatVisibilityPrivate {
		return ErrEncryptedOnly
	}
	if row.DeletedAt.Valid {
		return ErrMessageDeleted
	}
	emojis, err := o.q.SelectChatMessageEmojis(ctx, &repository.SelectChatMessageEmojisParams{
		Emoji: reaction, Workspace: workspace, Message: message,
	})
	if err != nil {
		i.logger.Warn("failed to count reactions", zap.Error(err))
		return db.Error(err)
	}
	if !emojis.Present && emojis.Emojis >= emoji.MaxReactions {
		return ErrTooManyReactions
	}
	added, err := o.q.InsertChatReaction(ctx, &repository.InsertChatReactionParams{
		Workspace: workspace, Message: message, UserID: actor.User, Emoji: reaction,
	})
	if err != nil {
		i.logger.Warn("failed to add reaction", zap.Error(err))
		return db.Error(err)
	}
	if added == 0 {
		return nil
	}
	if err = o.appendEvent(ctx, workspace, chat, EventReactionAdded, reactionEventData{
		Message: message, ThreadRoot: idPTR(row.ThreadRoot), User: actor.User, Emoji: reaction,
	}, nil, nil); err != nil {
		return err
	}
	if err = o.commit(ctx); err != nil {
		return err
	}
	MessagesReactionsTotal.Inc("added")
	return nil
}

// RemoveReaction removes the actor's reaction from a message.
func (i *Instance) RemoveReaction(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	reaction string,
	actor Actor,
	tx ...pgx.Tx,
) error {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return err
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if shortcode, custom := emoji.Custom(reaction); custom {
		// A deleted custom emoji has no reaction left.
		live, shareErr := o.shareCustomEmoji(ctx, workspace, shortcode)
		if shareErr != nil || !live {
			return shareErr
		}
	}
	_, row, err := i.lockOnMessage(ctx, o, workspace, chat, message, actor)
	if err != nil {
		return err
	}

	removed, err := o.q.DeleteChatReaction(ctx, &repository.DeleteChatReactionParams{
		Workspace: workspace, Message: message, UserID: actor.User, Emoji: reaction,
	})
	if err != nil {
		i.logger.Warn("failed to remove reaction", zap.Error(err))
		return db.Error(err)
	}
	if removed == 0 {
		return nil
	}
	if err = o.appendEvent(ctx, workspace, chat, EventReactionRemoved, reactionEventData{
		Message: message, ThreadRoot: idPTR(row.ThreadRoot), User: actor.User, Emoji: reaction,
	}, nil, nil); err != nil {
		return err
	}
	if err = o.commit(ctx); err != nil {
		return err
	}
	MessagesReactionsTotal.Inc("removed")
	return nil
}

// RemoveEmojiReactions removes every reaction of a workspace's messages
// with an emoji, in the caller's transaction, and sends a
// `reaction.removed` event for each one on a message not deleted. For a
// deleted custom emoji: the caller holds it locked, so no reaction with it
// is being added.
func (i *Instance) RemoveEmojiReactions(ctx context.Context, tx pgx.Tx, workspace types.IDV7, reaction string) error {
	o, err := i.begin(ctx, []pgx.Tx{tx})
	if err != nil {
		return err
	}
	rows, err := o.q.DeleteWorkspaceChatEmojiReactions(ctx, &repository.DeleteWorkspaceChatEmojiReactionsParams{
		Workspace: workspace, Emoji: reaction,
	})
	if err != nil {
		i.logger.Warn("failed to remove the reactions with an emoji", zap.Error(err))
		return db.Error(err)
	}
	// By chat: the chats are locked in their order.
	for _, r := range rows {
		if r.MessageDeleted {
			continue
		}
		if err = o.appendEvent(ctx, workspace, r.Chat, EventReactionRemoved, reactionEventData{
			Message: r.Message, ThreadRoot: idPTR(r.ThreadRoot), User: r.UserID, Emoji: reaction,
		}, nil, nil); err != nil {
			return err
		}
	}
	o.onCommit(func() {
		for range rows {
			MessagesReactionsTotal.Inc("removed")
		}
	})
	return nil
}

// shareCustomEmoji locks a custom emoji of the workspace against its
// deletion until the change ends, and tells whether it is live. Taken
// before the chat, like the deletion does.
func (o *op) shareCustomEmoji(ctx context.Context, workspace types.IDV7, shortcode string) (bool, error) {
	_, err := o.q.ShareLiveWorkspaceEmoji(ctx, &repository.ShareLiveWorkspaceEmojiParams{
		Workspace: workspace, Shortcode: shortcode,
	})
	if db.IsErrNotFound(err) {
		return false, nil
	}
	if err != nil {
		o.i.logger.Warn("failed to lock a custom emoji", zap.Error(err))
		return false, db.Error(err)
	}
	return true, nil
}

// attachReactions loads the reactions of messages, deleted ones aside.
func (i *Instance) attachReactions(
	ctx context.Context,
	q repository.TXQuerier,
	workspace types.IDV7,
	msgs []Message,
) error {
	ids := make([]types.IDV7, 0, len(msgs))
	for _, m := range msgs {
		if m.DeletedAt == nil {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	rows, err := q.SelectChatReactions(ctx, &repository.SelectChatReactionsParams{Workspace: workspace, Messages: ids})
	if err != nil {
		i.logger.Warn("failed to load reactions", zap.Error(err))
		return db.Error(err)
	}
	byMessage := make(map[types.IDV7][]Reaction, len(ids))
	for _, r := range rows {
		byMessage[r.Message] = append(byMessage[r.Message], Reaction{Emoji: r.Emoji, Users: r.Users})
	}
	for j := range msgs {
		msgs[j].Reactions = byMessage[msgs[j].ID]
	}
	return nil
}
