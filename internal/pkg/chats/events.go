package chats

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/realtime"
	"busypeople.tech/server/pkg/types"
)

// Event types of the change log.
const (
	EventChatCreated    = "chat.created"
	EventChatUpdated    = "chat.updated"
	EventChatDeleted    = "chat.deleted"
	EventMemberJoined   = "member.joined"
	EventMemberLeft     = "member.left"
	EventMemberUpdated  = "member.updated"
	EventMessageCreated = "message.created"
	EventMessageUpdated = "message.updated"
	EventMessageDeleted = "message.deleted"
)

const handlerChatEvent = "chats_deliver_event"

// Event is a change of a chat, as clients receive it.
type Event struct {
	Seq  int64           `json:"seq"`
	Type string          `json:"type"`
	Data json.RawMessage `json:"data,omitempty"`
}

// chatSnapshot is the data of chat.created and chat.updated events.
type chatSnapshot struct {
	Kind             string `json:"kind"`
	Visibility       string `json:"visibility"`
	State            string `json:"state"`
	Name             string `json:"name,omitempty"`
	Description      string `json:"description,omitempty"`
	MembersCanInvite bool   `json:"members_can_invite"`
	IsDefault        bool   `json:"is_default"`
}

// memberEventData is the data of member events.
type memberEventData struct {
	Users []types.IDV7 `json:"users"`
	Role  string       `json:"role,omitempty"`
	By    *types.IDV7  `json:"by,omitempty"`
}

// op is a write in progress: its transaction, and the outbox messages to
// flush once it commits.
type op struct {
	i     *Instance
	ownTx pgx.Tx
	tx    pgx.Tx
	q     *repository.Queries
	flush []types.IDV7
	// after runs once an owned transaction commits. In a caller's
	// transaction it does not run: the work must be safe to skip.
	after []func(context.Context)
}

func (i *Instance) begin(ctx context.Context, tx []pgx.Tx) (*op, error) {
	ownTx, txs, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	return &op{
		i:     i,
		ownTx: ownTx,
		tx:    txs[0],
		q:     i.db.Write().GetRepository().WithTx(txs[0]),
	}, nil
}

// rollback is deferred: a no-op once committed.
func (o *op) rollback(ctx context.Context) {
	db.RollbackIfNeeded(ctx, &o.ownTx, o.i.logger)
}

// commit commits an owned transaction, sends its events right away and runs
// its after-commit work. In a caller's transaction, the outbox processor
// sends the events after it commits.
func (o *op) commit(ctx context.Context) error {
	owned := o.ownTx != nil
	if err := db.CommitIfOwned(ctx, &o.ownTx); err != nil {
		return err
	}
	if !owned {
		return nil
	}
	if len(o.flush) > 0 {
		o.i.broker.Flush(ctx, o.flush...)
	}
	for _, f := range o.after {
		f(ctx)
	}
	return nil
}

// onCommit runs `f` once the change is committed: after an owned
// transaction commits, right away in a caller's one (which has no hook:
// a rollback of it still runs `f`). For metrics, which must not miss what
// a caller's transaction does.
func (o *op) onCommit(f func()) {
	if o.ownTx == nil {
		f()
		return
	}
	o.after = append(o.after, func(context.Context) { f() })
}

// appendEvent takes the chat's next seq, writes the change to its log and
// publishes it. `recipients` restricts it to some users (nil: every
// member); `also` adds users that are no longer members.
func (o *op) appendEvent(
	ctx context.Context,
	workspace, chat types.IDV7,
	eventType string,
	data any,
	recipients, also []types.IDV7,
) error {
	seq, err := o.nextSeq(ctx, workspace, chat)
	if err != nil {
		return err
	}
	return o.writeEvent(ctx, workspace, chat, seq, eventType, data, recipients, also)
}

// nextSeq takes the chat's next seq; the chat row stays locked until the
// transaction ends.
func (o *op) nextSeq(ctx context.Context, workspace, chat types.IDV7) (int64, error) {
	seq, err := o.q.NextChatSeq(ctx, &repository.NextChatSeqParams{Workspace: workspace, ID: chat})
	if db.IsErrNotFound(err) {
		return 0, ErrNoSuchChat
	}
	if err != nil {
		o.i.logger.Warn("failed to take the next chat seq", zap.Error(err))
		return 0, db.Error(err)
	}
	return seq, nil
}

// writeEvent writes a change with a seq taken by [op.nextSeq] to the
// chat's log and publishes it.
func (o *op) writeEvent(
	ctx context.Context,
	workspace, chat types.IDV7,
	seq int64,
	eventType string,
	data any,
	recipients, also []types.IDV7,
) error {
	payload, err := json.Marshal(data)
	if err != nil {
		return fmt.Errorf("failed to encode chat event: %w", err)
	}
	if _, err = o.q.InsertChatEvent(ctx, &repository.InsertChatEventParams{
		Workspace:  workspace,
		Chat:       chat,
		Seq:        seq,
		EventType:  eventType,
		EventData:  payload,
		Recipients: recipients,
	}); err != nil {
		o.i.logger.Warn("failed to write chat event", zap.Error(err))
		return db.Error(err)
	}
	if err = o.integrationChange(ctx, workspace, chat, eventType, data); err != nil {
		return err
	}
	return o.publish(ctx, workspace, chat, seq, eventType, payload, recipients, also)
}

// publish sends a chat event on the chat channel, routed by workspace.
func (o *op) publish(
	ctx context.Context,
	workspace, chat types.IDV7,
	seq int64,
	eventType string,
	payload json.RawMessage,
	recipients, also []types.IDV7,
) error {
	id, err := o.i.broker.Publish(ctx, broker.ChannelChat,
		messages.NewChatEvent(workspace, chat, seq, eventType, payload, recipients, also),
		broker.WithTX(o.tx),
		broker.WithRoutingKey(workspace.String()),
	)
	if err != nil {
		return fmt.Errorf("failed to publish chat event: %w", err)
	}
	o.flush = append(o.flush, id)
	return nil
}

func snapshot(c *Chat) chatSnapshot {
	return chatSnapshot{
		Kind:             string(c.Kind),
		Visibility:       string(c.Visibility),
		State:            string(c.State),
		Name:             c.Name,
		Description:      c.Description,
		MembersCanInvite: c.MembersCanInvite,
		IsDefault:        c.IsDefault,
	}
}

// deliverEvent forwards a chat event to the local sockets of its
// recipients: the given users, or the chat's members plus `also`, and then
// the sockets watching the chat (see [Instance.CheckWatch]).
func (i *Instance) deliverEvent(ctx context.Context, _ pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.ChatEvent](env)
	if err != nil {
		return err
	}
	if !i.realtime.HasWorkspace(msg.WorkspaceID) {
		return nil
	}
	users := msg.Recipients
	if len(users) == 0 {
		users, err = i.db.Read().GetRepository().SelectChatMemberIDs(ctx, &repository.SelectChatMemberIDsParams{
			Workspace: msg.WorkspaceID,
			Chat:      msg.ChatID,
		})
		if err != nil {
			return fmt.Errorf("failed to load chat members: %w", err)
		}
		users = append(users, msg.Also...)
	}
	var seq *int64
	if msg.Seq > 0 {
		seq = new(msg.Seq)
	}
	event := Event{Seq: msg.Seq, Type: msg.EventType, Data: msg.Data}
	send := func(to []types.IDV7, e Event) error {
		data, marshalErr := json.Marshal(e)
		if marshalErr != nil {
			return marshalErr
		}
		i.realtime.SendToUsers(msg.WorkspaceID, to, realtime.Frame{
			Type:      realtime.FrameChatEvent,
			Workspace: new(msg.WorkspaceID),
			Chat:      new(msg.ChatID),
			Seq:       seq,
			Data:      data,
		})
		return nil
	}
	if !namesPeer(event) {
		if err = send(users, event); err != nil || len(msg.Recipients) > 0 {
			return err
		}
		data, marshalErr := json.Marshal(event)
		if marshalErr != nil {
			return marshalErr
		}
		i.deliverToWatchers(ctx, msg, users, realtime.Frame{
			Type:      realtime.FrameChatEvent,
			Workspace: new(msg.WorkspaceID),
			Chat:      new(msg.ChatID),
			Seq:       seq,
			Data:      data,
		})
		return nil
	}
	// A direct chat's change tells each member who the other is.
	for _, u := range users {
		if err = send([]types.IDV7{u}, forRecipient(event, u)); err != nil {
			return err
		}
	}
	return nil
}

// namesPeer tells whether an event is a direct chat's chat.created or
// chat.updated, whose data gets a `peer` for each recipient.
func namesPeer(e Event) bool {
	if e.Type != EventChatCreated && e.Type != EventChatUpdated {
		return false
	}
	var d struct {
		Kind string `json:"kind"`
	}
	return json.Unmarshal(e.Data, &d) == nil && d.Kind == string(repository.ChatKindDirect)
}

// forRecipient adds to a direct chat's chat.created or chat.updated data
// the member who is not `user` (`peer`), from its `members`. Other events
// are returned unchanged.
func forRecipient(e Event, user types.IDV7) Event {
	if !namesPeer(e) {
		return e
	}
	var d map[string]json.RawMessage
	if json.Unmarshal(e.Data, &d) != nil {
		return e
	}
	var members []types.IDV7
	if json.Unmarshal(d["members"], &members) != nil {
		return e
	}
	peer := peerOf(members, user)
	if peer == nil {
		return e
	}
	raw, err := json.Marshal(peer)
	if err != nil {
		return e
	}
	d["peer"] = raw
	data, err := json.Marshal(d)
	if err != nil {
		return e
	}
	e.Data = data
	return e
}
