package chats

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

const (
	// DefaultMessagesPage is the number of messages of a page when none is
	// asked.
	DefaultMessagesPage = 50
	// MaxMessagesPage is the largest page of messages.
	MaxMessagesPage = 200
)

// MessagesParams selects a page of a chat's main timeline. At most one of
// `Before`, `After` and `Around` is set; none returns the latest messages.
type MessagesParams struct {
	// Before returns the messages before this seq.
	Before *int64
	// After returns the messages after this seq.
	After *int64
	// Around returns the messages around this message, half before and
	// half after; around its thread root for a thread reply.
	Around *types.IDV7
	Limit  int32
}

// MessageEdit is a previous version of a message.
type MessageEdit struct {
	Version  int32
	Body     string
	Mentions []types.IDV7
	// Payload is what it carried besides its text, as [Message.Payload].
	Payload json.RawMessage
	// Files are the attachments it had, in their order, whether they still
	// exist or not; nil when they were not kept (older versions, private
	// chats).
	Files []Attachment
	// Ciphertext, Epoch and Generation are an encrypted message's previous
	// version, opened with the keys of that MLS epoch and generation.
	Ciphertext []byte
	Epoch      *int64
	Generation *int64
	EditedBy   *types.IDV7
	EditedAt   time.Time
}

// MessageHistory is a message with its previous versions, oldest first.
type MessageHistory struct {
	Message Message
	Edits   []MessageEdit
}

// Messages returns a page of a chat's main timeline (thread replies left
// out), oldest first, for its readers: members, and anyone in the
// workspace for a public channel but those banned from it.
func (i *Instance) Messages(
	ctx context.Context,
	workspace, chat types.IDV7,
	actor Actor,
	p MessagesParams,
) ([]Message, error) {
	c, err := i.requireReader(ctx, workspace, chat, actor)
	if err != nil {
		return nil, err
	}
	q := i.db.Read().GetRepository()
	limit := pageSize(p.Limit)
	if p.Around != nil {
		rows, aroundErr := i.around(ctx, q, &c.Chat, *p.Around, limit)
		if aroundErr != nil {
			return nil, aroundErr
		}
		return i.withExtras(ctx, q, workspace, actor.User, messagesFromDB(rows))
	}
	var rows []*repository.ChatsMessage
	switch {
	case p.After != nil:
		rows, err = q.SelectChatTimelineAfter(ctx, &repository.SelectChatTimelineAfterParams{
			Workspace: workspace, Chat: chat, After: *p.After, MaxRows: limit,
		})
	default:
		before := int64(math.MaxInt64)
		if p.Before != nil {
			before = *p.Before
		}
		rows, err = q.SelectChatTimelineBefore(ctx, &repository.SelectChatTimelineBeforeParams{
			Workspace: workspace, Chat: chat, Before: before, MaxRows: limit,
		})
		slices.Reverse(rows)
	}
	if err != nil {
		i.logger.Warn("failed to list chat messages", zap.Error(err))
		return nil, db.Error(err)
	}
	return i.withExtras(ctx, q, workspace, actor.User, messagesFromDB(rows))
}

// Thread returns a thread root and its replies after the `after` seq,
// oldest first, for the chat's readers (members, anyone for a public
// channel).
func (i *Instance) Thread(
	ctx context.Context,
	workspace, chat, root types.IDV7,
	actor Actor,
	after int64,
	limit int32,
) (Message, []Message, error) {
	c, err := i.requireReader(ctx, workspace, chat, actor)
	if err != nil {
		return Message{}, nil, err
	}
	q := i.db.Read().GetRepository()
	row, err := i.message(ctx, q, &c.Chat, root)
	if err != nil {
		return Message{}, nil, err
	}
	if row.ThreadRoot.Valid {
		return Message{}, nil, ErrNoSuchMessage
	}
	replies, err := q.SelectChatThreadReplies(ctx, &repository.SelectChatThreadRepliesParams{
		Workspace: workspace, Root: root, After: after, MaxRows: pageSize(limit),
	})
	if err != nil {
		i.logger.Warn("failed to list thread replies", zap.Error(err))
		return Message{}, nil, db.Error(err)
	}
	all, err := i.withExtras(
		ctx,
		q,
		workspace,
		actor.User,
		append([]Message{messageFromDB(row, false)}, messagesFromDB(replies)...),
	)
	if err != nil {
		return Message{}, nil, err
	}
	return all[0], all[1:], nil
}

// MessageEdits returns a message with its previous versions. Its author,
// the chat's admins and workspace admins read the history of a message;
// only workspace admins read a deleted message, whose content they see.
// Workspace admins' reads are recorded in the admin log.
func (i *Instance) MessageEdits(
	ctx context.Context,
	workspace, chat, id types.IDV7,
	actor Actor,
) (MessageHistory, error) {
	o, err := i.begin(ctx, nil)
	if err != nil {
		return MessageHistory{}, err
	}
	defer o.rollback(ctx)

	c, err := i.Get(ctx, workspace, chat, actor, o.tx)
	if err != nil {
		return MessageHistory{}, err
	}
	if !actor.WorkspaceAdmin {
		if err = i.checkReader(ctx, &c, actor); err != nil {
			return MessageHistory{}, err
		}
	}
	row, err := i.message(ctx, o.q, &c.Chat, id)
	if err != nil {
		return MessageHistory{}, err
	}
	own := c.Membership != nil && isAuthor(row, actor.User)
	allowed := actor.WorkspaceAdmin || (!row.DeletedAt.Valid && (own || isChatAdmin(c.Membership)))
	if !allowed {
		return MessageHistory{}, ErrForbidden
	}
	rows, err := o.q.SelectChatMessageEdits(ctx, &repository.SelectChatMessageEditsParams{
		Workspace: workspace,
		Message:   id,
	})
	if err != nil {
		i.logger.Warn("failed to list chat message edits", zap.Error(err))
		return MessageHistory{}, db.Error(err)
	}
	if !own || row.DeletedAt.Valid {
		if err = i.logAdminAction(ctx, o, &c.Chat, c.Membership, actor, repository.AdminLogActionRead,
			"read_message_history", "message", id.String()); err != nil {
			return MessageHistory{}, err
		}
	}
	revealed := []Message{messageFromDB(row, true)}
	if err = i.attachAttachments(ctx, o.q, workspace, revealed, true); err != nil {
		return MessageHistory{}, err
	}
	if err = o.commit(ctx); err != nil {
		return MessageHistory{}, err
	}
	edits, err := messageEditsFromDB(rows)
	if err != nil {
		return MessageHistory{}, err
	}
	return MessageHistory{Message: revealed[0], Edits: edits}, nil
}

// messageEditsFromDB reads the previous versions of a message.
func messageEditsFromDB(rows []*repository.ChatsMessagesEdit) ([]MessageEdit, error) {
	out := make([]MessageEdit, 0, len(rows))
	for _, e := range rows {
		files, err := versionFiles(e.Files)
		if err != nil {
			return nil, err
		}
		out = append(out, MessageEdit{
			Version:    e.Version,
			Body:       db.ToString(e.Body),
			Mentions:   e.Mentions,
			Payload:    payloadForApps(e.Payload),
			Files:      files,
			Ciphertext: e.Ciphertext,
			Epoch:      db.ToInt8PTR(e.Epoch),
			Generation: db.ToInt8PTR(e.MlsGeneration),
			EditedBy:   idPTR(e.EditedBy),
			EditedAt:   e.EditedAt,
		})
	}
	return out, nil
}

// versionFiles reads the files kept with a previous version of a message; nil
// when they were not kept.
func versionFiles(kept []byte) ([]Attachment, error) {
	if len(kept) == 0 {
		return nil, nil
	}
	var files []Attachment
	if err := json.Unmarshal(kept, &files); err != nil {
		return nil, fmt.Errorf("failed to read the files of a message version: %w", err)
	}
	return files, nil
}

// around loads the main timeline around a message: half of the page
// before it, the rest from it on.
func (i *Instance) around(
	ctx context.Context,
	q repository.TXQuerier,
	c *Chat,
	id types.IDV7,
	limit int32,
) ([]*repository.ChatsMessage, error) {
	row, err := i.message(ctx, q, c, id)
	if err != nil {
		return nil, err
	}
	if row.ThreadRoot.Valid {
		if row, err = i.message(ctx, q, c, row.ThreadRoot.IDV7); err != nil {
			return nil, err
		}
	}
	before, err := q.SelectChatTimelineBefore(ctx, &repository.SelectChatTimelineBeforeParams{
		Workspace: c.Workspace, Chat: c.ID, Before: row.Seq, MaxRows: limit / 2,
	})
	if err != nil {
		i.logger.Warn("failed to list chat messages", zap.Error(err))
		return nil, db.Error(err)
	}
	after, err := q.SelectChatTimelineAfter(ctx, &repository.SelectChatTimelineAfterParams{
		Workspace: c.Workspace,
		Chat:      c.ID,
		After:     row.Seq - 1,
		MaxRows:   limit - int32(len(before)),
	})
	if err != nil {
		i.logger.Warn("failed to list chat messages", zap.Error(err))
		return nil, db.Error(err)
	}
	slices.Reverse(before)
	return append(before, after...), nil
}

// Quote returns a message, with its chat, for a reader showing it
// elsewhere (a document quoting it): [ErrNoSuchMessage] when there is none
// in the workspace, and the chat's errors ([ErrNoSuchChat], [ErrNotMember],
// [ErrBanned], [ErrPrivateUnavailable], [ErrDisabled]) when the actor may
// not read it. A deleted message keeps its date and author, without
// content; an encrypted one (private chats) has its ciphertext and epoch
// instead of a body.
func (i *Instance) Quote(ctx context.Context, workspace, id types.IDV7, actor Actor) (Message, ChatWithMember, error) {
	if err := i.RequireEnabled(ctx, workspace); err != nil {
		return Message{}, ChatWithMember{}, err
	}
	row, err := i.db.Read().GetRepository().SelectChatMessage(ctx, &repository.SelectChatMessageParams{
		Workspace: workspace, ID: id,
	})
	if db.IsErrNotFound(err) {
		return Message{}, ChatWithMember{}, ErrNoSuchMessage
	}
	if err != nil {
		i.logger.Warn("failed to load chat message", zap.Error(err))
		return Message{}, ChatWithMember{}, db.Error(err)
	}
	c, err := i.requireReader(ctx, workspace, row.Chat, actor)
	if err != nil {
		return Message{}, ChatWithMember{}, err
	}
	return messageFromDB(row, false), c, nil
}

// RequireReader returns a chat the actor may read, for features beside
// chats (reminders set from one): a chat they are a member of, or a public
// channel they are not banned from. It answers the chat's errors
// ([ErrNoSuchChat], [ErrNotMember], [ErrBanned], [ErrPrivateUnavailable],
// [ErrDisabled]) otherwise.
func (i *Instance) RequireReader(ctx context.Context, workspace, chat types.IDV7, actor Actor) (ChatWithMember, error) {
	if err := i.RequireEnabled(ctx, workspace); err != nil {
		return ChatWithMember{}, err
	}
	return i.requireReader(ctx, workspace, chat, actor)
}

// requireReader returns a chat the actor may read: one they are a member
// of, or a public channel they are not banned from.
func (i *Instance) requireReader(ctx context.Context, workspace, chat types.IDV7, actor Actor) (ChatWithMember, error) {
	c, err := i.Get(ctx, workspace, chat, actor)
	if err != nil {
		return ChatWithMember{}, err
	}
	if err = i.checkReader(ctx, &c, actor); err != nil {
		return ChatWithMember{}, err
	}
	return c, nil
}

// checkReader tells whether the actor may read a chat's content: its
// members, and anyone in the workspace for a public channel but those
// banned from it ([ErrBanned]). Others get [ErrNotMember].
func (i *Instance) checkReader(ctx context.Context, c *ChatWithMember, actor Actor) error {
	if active(c.Membership) {
		return nil
	}
	if !isPublicChannel(&c.Chat) {
		return ErrNotMember
	}
	banned, err := i.db.Read().GetRepository().IsChatBanned(ctx,
		&repository.IsChatBannedParams{Workspace: c.Workspace, Chat: c.ID, UserID: actor.User})
	if err != nil {
		i.logger.Warn("failed to check chat ban", zap.Error(err))
		return db.Error(err)
	}
	if banned {
		return ErrBanned
	}
	return nil
}

// requireMember returns a chat the actor is a member of.
func (i *Instance) requireMember(ctx context.Context, workspace, chat types.IDV7, actor Actor) (ChatWithMember, error) {
	c, err := i.Get(ctx, workspace, chat, actor)
	if err != nil {
		return ChatWithMember{}, err
	}
	if !active(c.Membership) {
		return ChatWithMember{}, ErrNotMember
	}
	return c, nil
}

// withExtras loads the reactions, attachments, pins and polls of messages,
// for a reader (their own poll votes).
func (i *Instance) withExtras(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, reader types.IDV7,
	msgs []Message,
) ([]Message, error) {
	if err := i.attachReactions(ctx, q, workspace, msgs); err != nil {
		return nil, err
	}
	if err := i.attachAttachments(ctx, q, workspace, msgs, false); err != nil {
		return nil, err
	}
	if err := i.attachPins(ctx, q, workspace, msgs); err != nil {
		return nil, err
	}
	if err := i.attachPolls(ctx, q, workspace, reader, msgs); err != nil {
		return nil, err
	}
	if err := i.attachUnreadReplies(ctx, q, workspace, reader, msgs); err != nil {
		return nil, err
	}
	return msgs, nil
}

// attachUnreadReplies counts, on the thread roots the reader follows, the
// replies by others they have not read.
func (i *Instance) attachUnreadReplies(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, reader types.IDV7,
	msgs []Message,
) error {
	roots := make([]types.IDV7, 0, len(msgs))
	for _, m := range msgs {
		if m.ThreadRoot == nil && m.ThreadRepliesCount > 0 && m.DeletedAt == nil {
			roots = append(roots, m.ID)
		}
	}
	if len(roots) == 0 {
		return nil
	}
	rows, err := q.SelectChatThreadsUnread(ctx, &repository.SelectChatThreadsUnreadParams{
		Workspace: workspace, UserID: reader, Roots: roots,
	})
	if err != nil {
		i.logger.Warn("failed to count unread thread replies", zap.Error(err))
		return db.Error(err)
	}
	unread := make(map[types.IDV7]int32, len(rows))
	for _, r := range rows {
		unread[r.Root] = r.Unread
	}
	for j := range msgs {
		msgs[j].UnreadReplies = unread[msgs[j].ID]
	}
	return nil
}

func messagesFromDB(rows []*repository.ChatsMessage) []Message {
	out := make([]Message, 0, len(rows))
	for _, r := range rows {
		out = append(out, messageFromDB(r, false))
	}
	return out
}

func pageSize(limit int32) int32 {
	switch {
	case limit <= 0:
		return DefaultMessagesPage
	case limit > MaxMessagesPage:
		return MaxMessagesPage
	}
	return limit
}
