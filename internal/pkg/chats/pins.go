package chats

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

// ErrTooManyPins is returned when a chat already has [MaxPins] pinned
// messages.
var ErrTooManyPins = errors.New("too many pinned messages")

// MaxPins is the number of messages a chat can have pinned.
const MaxPins = 100

// Pin events.
const (
	EventMessagePinned   = "message.pinned"
	EventMessageUnpinned = "message.unpinned"
	// SystemMessagePinned is the system message of a pin.
	SystemMessagePinned = "message_pinned"
)

// Pin is a pinned message.
type Pin struct {
	Message  Message
	PinnedBy *types.IDV7
	PinnedAt time.Time
}

// pinEventData is the data of pin events.
type pinEventData struct {
	Message types.IDV7  `json:"message"`
	By      *types.IDV7 `json:"by,omitempty"`
}

// PinMessage pins a message of a chat. Any member pins any message that is
// not deleted; pinning it again does nothing.
func (i *Instance) PinMessage(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) error {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return err
	}
	o, c, row, err := i.beginOnMessage(ctx, workspace, chat, message, actor, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	if row.DeletedAt.Valid {
		return ErrMessageDeleted
	}
	pinned, err := o.q.InsertChatPin(ctx, &repository.InsertChatPinParams{
		Workspace: workspace, Chat: chat, Message: message, PinnedBy: types.NewNullIDV7FromIDV7(&actor.User),
	})
	if err != nil {
		i.logger.Warn("failed to pin message", zap.Error(err))
		return db.Error(err)
	}
	if pinned == 0 {
		return nil
	}
	count, err := o.q.CountChatPins(ctx, &repository.CountChatPinsParams{Workspace: workspace, Chat: chat})
	if err != nil {
		i.logger.Warn("failed to count pins", zap.Error(err))
		return db.Error(err)
	}
	if count > MaxPins {
		return ErrTooManyPins
	}
	if err = o.appendEvent(ctx, workspace, chat, EventMessagePinned,
		pinEventData{Message: message, By: &actor.User}, nil, nil); err != nil {
		return err
	}
	if err = o.systemMessage(
		ctx,
		c,
		SystemData{Event: SystemMessagePinned, By: &actor.User, Message: &message},
	); err != nil {
		return err
	}
	return o.commit(ctx)
}

// UnpinMessage unpins a message of a chat. Any member unpins any pin.
func (i *Instance) UnpinMessage(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) error {
	if err := i.workHours.Check(ctx, workspace, actor.User, workhours.Chat); err != nil {
		return err
	}
	o, _, _, err := i.beginOnMessage(ctx, workspace, chat, message, actor, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	if err = o.unpin(ctx, workspace, chat, message, &actor.User); err != nil {
		return err
	}
	return o.commit(ctx)
}

// Pins returns the pinned messages of a chat, most recently pinned first,
// for its readers (members, anyone for a public channel).
func (i *Instance) Pins(ctx context.Context, workspace, chat types.IDV7, actor Actor) ([]Pin, error) {
	if _, err := i.requireReader(ctx, workspace, chat, actor); err != nil {
		return nil, err
	}
	q := i.db.Read().GetRepository()
	rows, err := q.SelectChatPinnedMessages(ctx, &repository.SelectChatPinnedMessagesParams{
		Workspace: workspace, Chat: chat,
	})
	if err != nil {
		i.logger.Warn("failed to list pins", zap.Error(err))
		return nil, db.Error(err)
	}
	msgs := make([]Message, 0, len(rows))
	for _, r := range rows {
		msgs = append(msgs, messageFromDB(&r.ChatsMessage, false))
	}
	if msgs, err = i.withExtras(ctx, q, workspace, actor.User, msgs); err != nil {
		return nil, err
	}
	out := make([]Pin, 0, len(rows))
	for j, r := range rows {
		out = append(out, Pin{Message: msgs[j], PinnedBy: idPTR(r.PinnedBy), PinnedAt: r.PinnedAt})
	}
	return out, nil
}

// unpin removes a pin and tells the members; nothing when the message was
// not pinned.
func (o *op) unpin(ctx context.Context, workspace, chat, message types.IDV7, by *types.IDV7) error {
	unpinned, err := o.q.DeleteChatPin(ctx, &repository.DeleteChatPinParams{
		Workspace: workspace, Chat: chat, Message: message,
	})
	if err != nil {
		o.i.logger.Warn("failed to unpin message", zap.Error(err))
		return db.Error(err)
	}
	if unpinned == 0 {
		return nil
	}
	return o.appendEvent(ctx, workspace, chat, EventMessageUnpinned, pinEventData{Message: message, By: by}, nil, nil)
}

// beginOnMessage starts a change about a message: the chat locked, the
// actor a member, the chat writable and the message in it. The caller
// rolls the returned operation back.
func (i *Instance) beginOnMessage(
	ctx context.Context,
	workspace, chat, message types.IDV7,
	actor Actor,
	tx []pgx.Tx,
) (*op, *Chat, *repository.ChatsMessage, error) {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return nil, nil, nil, err
	}
	c, row, err := i.lockOnMessage(ctx, o, workspace, chat, message, actor)
	if err != nil {
		o.rollback(ctx)
		return nil, nil, nil, err
	}
	return o, c, row, nil
}

// lockOnMessage is [Instance.beginOnMessage] in a change already begun:
// the chat locked, the actor a member, the chat writable and the message
// in it.
func (i *Instance) lockOnMessage(
	ctx context.Context,
	o *op,
	workspace, chat, message types.IDV7,
	actor Actor,
) (*Chat, *repository.ChatsMessage, error) {
	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err == nil && !active(m) {
		err = ErrNotMember
	}
	if err == nil && !writable(c) {
		err = ErrReadOnly
	}
	if err != nil {
		return nil, nil, err
	}
	row, err := i.message(ctx, o.q, c, message)
	if err != nil {
		return nil, nil, err
	}
	return c, row, nil
}

// attachPins marks the pinned messages.
func (i *Instance) attachPins(ctx context.Context, q repository.TXQuerier, workspace types.IDV7, msgs []Message) error {
	ids := make([]types.IDV7, 0, len(msgs))
	for _, m := range msgs {
		if m.DeletedAt == nil {
			ids = append(ids, m.ID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	pinned, err := q.SelectChatPinnedAmong(
		ctx,
		&repository.SelectChatPinnedAmongParams{Workspace: workspace, Messages: ids},
	)
	if err != nil {
		i.logger.Warn("failed to load pins", zap.Error(err))
		return db.Error(err)
	}
	set := make(map[types.IDV7]bool, len(pinned))
	for _, id := range pinned {
		set[id] = true
	}
	for j := range msgs {
		msgs[j].Pinned = set[msgs[j].ID]
	}
	return nil
}
