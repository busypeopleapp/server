package chats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrEventsExpired is returned when catching up from a point older than
	// the workspace keeps the change log: the client reloads the latest
	// messages.
	ErrEventsExpired = errors.New("chat events expired")
	// ErrNotFollowing is returned when marking read a thread the actor
	// does not follow.
	ErrNotFollowing = errors.New("not following this thread")
)

// Read position events. They take no seq and are not in the change log:
// they only go to the reader's other devices, live. `Sync` returns the
// positions to a device that missed them.
const (
	EventMemberRead = "member.read"
	EventThreadRead = "thread.read"
)

// Change log pages.
const (
	// DefaultEventsPage is the number of events of a page when none is
	// asked.
	DefaultEventsPage = 200
	// MaxEventsPage is the largest page of events.
	MaxEventsPage = 1000
	// UnreadCap is the highest unread count returned; clients show it as
	// "99+".
	UnreadCap = 100
)

// SyncEntry is the state of one chat of a user: its last change, the
// user's read position and unread counts, each up to [UnreadCap].
type SyncEntry struct {
	Chat        types.IDV7
	LastSeq     int64
	LastReadSeq int64
	// Unread counts the messages of the main timeline by others.
	Unread int32
	// Mentions counts the unread ones that mention the user, @channel or
	// @here.
	Mentions int32
	// Threads counts the followed threads with unread replies.
	Threads int32
	// Devices digests a private chat's members and their active encryption
	// devices: it changes when a member joins or leaves, or adds or revokes
	// a device. Empty for other chats.
	Devices string
	// UnreadThread is the root of the followed thread with the latest
	// unread reply; nil when Threads is 0.
	UnreadThread *types.IDV7
}

// readEventData is the data of read position events.
type readEventData struct {
	Seq  int64       `json:"seq"`
	Root *types.IDV7 `json:"root,omitempty"`
}

// MarkRead moves the actor's read position in a chat forward, up to `seq`
// and never past the chat's last change. It does not lock the chat: reads
// are frequent in large channels. Returns the new position.
func (i *Instance) MarkRead(
	ctx context.Context,
	workspace, chat types.IDV7,
	seq int64,
	actor Actor,
	tx ...pgx.Tx,
) (int64, error) {
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	pos, err := q.UpdateChatMemberRead(ctx, &repository.UpdateChatMemberReadParams{
		Seq: seq, Workspace: workspace, Chat: chat, UserID: actor.User,
	})
	if db.IsErrNotFound(err) {
		return 0, ErrNotMember
	}
	if err != nil {
		i.logger.Warn("failed to mark chat read", zap.Error(err))
		return 0, db.Error(err)
	}
	i.relayRead(ctx, workspace, chat, actor.User, EventMemberRead, readEventData{Seq: pos})
	return pos, nil
}

// MarkThreadRead moves the actor's read position in a thread they follow
// forward. Returns the new position.
func (i *Instance) MarkThreadRead(
	ctx context.Context,
	workspace, chat, root types.IDV7,
	seq int64,
	actor Actor,
	tx ...pgx.Tx,
) (int64, error) {
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	pos, err := q.UpdateChatThreadRead(ctx, &repository.UpdateChatThreadReadParams{
		Seq: seq, Workspace: workspace, Chat: chat, Root: root, UserID: actor.User,
	})
	if db.IsErrNotFound(err) {
		return 0, ErrNotFollowing
	}
	if err != nil {
		i.logger.Warn("failed to mark thread read", zap.Error(err))
		return 0, db.Error(err)
	}
	i.relayRead(ctx, workspace, chat, actor.User, EventThreadRead, readEventData{Seq: pos, Root: &root})
	return pos, nil
}

// Sync returns the state of each chat of a user, most recently active
// first, so a client refreshes its list and badges in one call. Private
// chats are left out while the workspace turned them off.
func (i *Instance) Sync(ctx context.Context, workspace, user types.IDV7) ([]SyncEntry, error) {
	withPrivate, err := i.privateEnabled(ctx, workspace)
	if err != nil {
		return nil, err
	}
	rows, err := i.db.Read().GetRepository().SelectChatsSync(ctx, &repository.SelectChatsSyncParams{
		Workspace:   workspace,
		UserID:      user,
		WithPrivate: withPrivate,
	})
	if err != nil {
		i.logger.Warn("failed to sync chats", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]SyncEntry, 0, len(rows))
	for _, r := range rows {
		out = append(out, SyncEntry{
			Chat:         r.ID,
			LastSeq:      r.LastSeq,
			LastReadSeq:  r.LastReadSeq,
			Unread:       r.Unread,
			Mentions:     r.Mentions,
			Threads:      r.Threads,
			UnreadThread: idPTR(r.UnreadThread),
			Devices:      r.Devices,
		})
	}
	return out, nil
}

// Events returns the changes of a chat after the `after` seq, oldest
// first, for a reader (members, anyone for a public channel); events for
// other users only are left out, so seqs may skip. `more` tells that
// another page follows. Catching up from beyond the workspace's retention
// is [ErrEventsExpired].
func (i *Instance) Events(
	ctx context.Context,
	workspace, chat types.IDV7,
	actor Actor,
	after int64,
	limit int32,
) ([]Event, bool, error) {
	c, err := i.requireReader(ctx, workspace, chat, actor)
	if err != nil {
		return nil, false, err
	}
	if after >= c.LastSeq {
		return []Event{}, false, nil
	}
	months, err := i.workspaceSettings.Int(ctx, workspace, WorkspaceEventsRetentionMonths)
	if err != nil {
		return nil, false, fmt.Errorf("failed to read the events retention: %w", err)
	}
	since := uuidFloor(time.Now().AddDate(0, -int(months), 0))
	q := i.db.Read().GetRepository()
	first, err := q.SelectChatFirstEventSeq(ctx, &repository.SelectChatFirstEventSeqParams{
		Workspace: workspace, Chat: chat, Since: since,
	})
	if err != nil {
		i.logger.Warn("failed to look up the chat change log", zap.Error(err))
		return nil, false, db.Error(err)
	}
	if first == 0 || first > after+1 {
		return nil, false, ErrEventsExpired
	}
	limit = eventsPageSize(limit)
	rows, err := q.SelectChatEventsAfter(ctx, &repository.SelectChatEventsAfterParams{
		Workspace: workspace, Chat: chat, After: after, Since: since, UserID: actor.User, MaxRows: limit + 1,
	})
	if err != nil {
		i.logger.Warn("failed to read the chat change log", zap.Error(err))
		return nil, false, db.Error(err)
	}
	more := len(rows) > int(limit)
	if more {
		rows = rows[:limit]
	}
	out := make([]Event, 0, len(rows))
	for _, r := range rows {
		out = append(out, forRecipient(Event{Seq: r.Seq, Type: r.Type, Data: r.Data}, actor.User))
	}
	return out, more, nil
}

// relayRead tells the reader's other devices about a new read position.
// Missing it is harmless: `Sync` returns the positions.
func (i *Instance) relayRead(ctx context.Context, workspace, chat, user types.IDV7, eventType string, data any) {
	payload, err := json.Marshal(data)
	if err != nil {
		return
	}
	event, err := json.Marshal(Event{Type: eventType, Data: payload})
	if err != nil {
		return
	}
	if err = i.realtime.Relay(ctx, workspace, []types.IDV7{user}, realtime.Frame{
		Type:      realtime.FrameChatEvent,
		Workspace: &workspace,
		Chat:      &chat,
		Data:      event,
	}); err != nil {
		i.logger.Warn("failed to relay read position", zap.Error(err))
	}
}

// uuidFloor is the lowest UUIDv7 of a time: its millisecond prefix followed
// by zeros, as `chats_uuidv7_floor` in SQL. Not a valid UUIDv7 itself, only
// a bound.
func uuidFloor(t time.Time) types.IDV7 {
	var u uuid.UUID
	ms := t.UnixMilli()
	for j := range 6 {
		u[j] = byte(ms >> (8 * (5 - j)))
	}
	return types.IDV7{ID: u}
}

func eventsPageSize(limit int32) int32 {
	switch {
	case limit <= 0:
		return DefaultEventsPage
	case limit > MaxEventsPage:
		return MaxEventsPage
	}
	return limit
}
