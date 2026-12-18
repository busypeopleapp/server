package chats

import (
	"context"
	"slices"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ListParams filters the chats of a user.
type ListParams struct {
	Kind         *repository.ChatKind
	WithHidden   bool
	WithArchived bool
}

// DirectoryEntry is a public channel in the workspace directory.
type DirectoryEntry struct {
	Chat

	IsMember bool
}

// Get returns a chat the actor can see, with the actor's membership. A
// chat the actor cannot see is [ErrNoSuchChat].
func (i *Instance) Get(
	ctx context.Context,
	workspace, id types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) (ChatWithMember, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	row, err := q.SelectChat(ctx, &repository.SelectChatParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return ChatWithMember{}, ErrNoSuchChat
	}
	if err != nil {
		i.logger.Warn("failed to get chat", zap.Error(err))
		return ChatWithMember{}, db.Error(err)
	}
	c := chatFromDB(&row.Chat)
	c.MembersCount = row.MembersCount
	m, err := i.membership(ctx, q, workspace, id, actor.User)
	if err != nil {
		return ChatWithMember{}, err
	}
	if !canSee(&c, m, actor) {
		return ChatWithMember{}, ErrNoSuchChat
	}
	if err = i.checkAvailable(ctx, &c); err != nil {
		return ChatWithMember{}, err
	}
	if err = i.directMembers(ctx, q, &c, m, actor.User); err != nil {
		return ChatWithMember{}, err
	}
	return ChatWithMember{Chat: c, Membership: m}, nil
}

// ListMine returns the chats a user is a member of, most recently active
// first. Private chats are left out while the workspace turned them off.
func (i *Instance) ListMine(ctx context.Context, workspace, user types.IDV7, p ListParams) ([]ChatWithMember, error) {
	withPrivate, err := i.privateEnabled(ctx, workspace)
	if err != nil {
		return nil, err
	}
	params := &repository.SelectUserChatsParams{
		Workspace:    workspace,
		UserID:       user,
		WithHidden:   p.WithHidden,
		WithArchived: p.WithArchived,
		WithPrivate:  withPrivate,
	}
	if p.Kind != nil {
		params.Kind = repository.NullChatKind{ChatKind: *p.Kind, Valid: true}
	}
	rows, err := i.db.Read().GetRepository().SelectUserChats(ctx, params)
	if err != nil {
		i.logger.Warn("failed to list chats", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]ChatWithMember, 0, len(rows))
	for _, r := range rows {
		c := chatFromDB(&r.Chat)
		c.MembersCount = r.MembersCount
		c.Peer = idPTR(r.Peer)
		if c.Kind == repository.ChatKindDirect && c.Peer == nil && c.withSelf {
			// A chat with oneself: the reader is the peer. Alone in
			// another, the other's membership is gone (erased): no peer.
			c.Peer = new(r.ChatsMember.User)
		}
		m := memberFromDB(&r.ChatsMember)
		out = append(out, ChatWithMember{Chat: c, Membership: &m})
	}
	return out, nil
}

// Directory lists the public channels of a workspace, with whether the
// user is a member: the default channel first, then by name; or, with
// `byMembers`, most members first, then by name. `name` filters on a part
// of the name.
func (i *Instance) Directory(
	ctx context.Context,
	workspace, user types.IDV7,
	name string,
	byMembers bool,
	offset, limit int32,
) ([]DirectoryEntry, int64, error) {
	q := i.db.Read().GetRepository()
	rows, err := q.SelectChannelDirectory(ctx, &repository.SelectChannelDirectoryParams{
		UserID:    user,
		Workspace: workspace,
		Name:      db.NullString(name),
		ByMembers: byMembers,
		SkipRows:  offset,
		MaxRows:   limit,
	})
	if err != nil {
		i.logger.Warn("failed to list channel directory", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	total, err := q.CountChannelDirectory(ctx, &repository.CountChannelDirectoryParams{
		Workspace: workspace,
		Name:      db.NullString(name),
	})
	if err != nil {
		i.logger.Warn("failed to count channel directory", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	out := make([]DirectoryEntry, 0, len(rows))
	for _, r := range rows {
		c := chatFromDB(&r.Chat)
		c.MembersCount = r.MembersCount
		out = append(out, DirectoryEntry{Chat: c, IsMember: r.IsMember})
	}
	return out, total, nil
}

// SearchGrantable lists, by name, the chats whose participants the user
// can grant access to (to a document, for instance): the chats the user
// takes part in and the public channels, but direct and archived chats.
// `name` filters on a part of the name.
func (i *Instance) SearchGrantable(
	ctx context.Context,
	workspace, user types.IDV7,
	name string,
	limit int32,
) ([]Chat, error) {
	rows, err := i.db.Read().GetRepository().SearchGrantableChats(ctx, &repository.SearchGrantableChatsParams{
		Workspace: workspace,
		UserID:    user,
		Name:      db.NullString(name),
		MaxRows:   limit,
	})
	if err != nil {
		i.logger.Warn("failed to search grantable chats", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make([]Chat, 0, len(rows))
	for _, r := range rows {
		c := chatFromDB(&r.Chat)
		c.MembersCount = r.MembersCount
		out = append(out, c)
	}
	return out, nil
}

// ListMembers lists the members of a chat the actor can see, admins first.
func (i *Instance) ListMembers(
	ctx context.Context,
	workspace, chat types.IDV7,
	actor Actor,
	offset, limit int32,
) ([]Member, int64, error) {
	if _, err := i.Get(ctx, workspace, chat, actor); err != nil {
		return nil, 0, err
	}
	rows, err := i.db.Read().GetRepository().SelectChatMembers(ctx, &repository.SelectChatMembersParams{
		Workspace: workspace,
		Chat:      chat,
		SkipRows:  offset,
		MaxRows:   limit,
	})
	if err != nil {
		i.logger.Warn("failed to list chat members", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	// Members removed from the workspace are left out, so the total is
	// counted with them out too, not read from the chat.
	var total int64
	out := make([]Member, 0, len(rows))
	for _, r := range rows {
		total = r.FullCount
		out = append(out, memberFromDB(&r.ChatsMember))
	}
	return out, total, nil
}

// membership returns a user's membership of a chat, nil when not a member.
func (i *Instance) membership(
	ctx context.Context,
	q repository.TXQuerier,
	workspace, chat, user types.IDV7,
) (*Member, error) {
	row, err := q.SelectChatMember(
		ctx,
		&repository.SelectChatMemberParams{Workspace: workspace, Chat: chat, UserID: user},
	)
	if db.IsErrNotFound(err) {
		return nil, nil //nolint:nilnil // not a member
	}
	if err != nil {
		i.logger.Warn("failed to get chat membership", zap.Error(err))
		return nil, db.Error(err)
	}
	m := memberFromDB(row)
	return &m, nil
}

// directMembers sets who a direct chat is with: `Peer` for one of its
// members, both `Members` for a reader who is not one.
func (i *Instance) directMembers(
	ctx context.Context,
	q repository.TXQuerier,
	c *Chat,
	m *Member,
	reader types.IDV7,
) error {
	if c.Kind != repository.ChatKindDirect {
		return nil
	}
	ids, err := q.SelectChatMemberIDs(ctx, &repository.SelectChatMemberIDsParams{Workspace: c.Workspace, Chat: c.ID})
	if err != nil {
		i.logger.Warn("failed to load direct chat members", zap.Error(err))
		return db.Error(err)
	}
	if m == nil {
		c.Members = ids
		return nil
	}
	c.Peer = peerOf(ids, reader)
	if c.Peer != nil && *c.Peer == reader && !c.withSelf {
		// Alone in a chat with someone else: their membership is gone
		// (erased), no peer.
		c.Peer = nil
	}
	return nil
}

// peerOf returns the member of a pair who is not `user`; `user` in a
// direct chat with oneself.
func peerOf(members []types.IDV7, user types.IDV7) *types.IDV7 {
	for _, id := range members {
		if id != user {
			return new(id)
		}
	}
	if slices.Contains(members, user) {
		return new(user)
	}
	return nil
}
