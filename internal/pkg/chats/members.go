package chats

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// PrefsParams changes the actor's own preferences for a chat: nil fields
// are left unchanged. `Muted` mutes the chat until `MutedUntil`, or until
// the actor turns it back on when `MutedUntil` is nil; `MutedUntil` alone
// mutes too.
type PrefsParams struct {
	Notify     *repository.ChatNotify
	Muted      *bool
	MutedUntil *time.Time
	Hidden     *bool
}

// Ban is a user banned from a channel.
type Ban struct {
	User      types.IDV7  `json:"user"`
	BannedBy  *types.IDV7 `json:"banned_by,omitempty"`
	CreatedAt time.Time   `json:"created_at"`
}

// AddMembers adds people to a channel or a group. Channels: channel
// admins, workspace admins, and members when the channel is public or lets
// members invite. Groups: any member, up to the workspace's group size.
// Returns the users actually added.
func (i *Instance) AddMembers(
	ctx context.Context,
	workspace, chat types.IDV7,
	users []types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) ([]types.IDV7, error) {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return nil, err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return nil, err
	}
	if err = i.checkCanAdd(ctx, o, c, m, actor, len(users)); err != nil {
		return nil, err
	}
	others, err := i.otherMembers(ctx, workspace, actor.User, users)
	if err != nil {
		return nil, err
	}
	if c.Visibility == repository.ChatVisibilityPrivate {
		if err = i.refuseBots(ctx, others); err != nil {
			return nil, err
		}
	}
	for _, u := range others {
		if err = i.checkNotBanned(ctx, o, workspace, chat, u); err != nil {
			return nil, err
		}
	}
	added, err := i.insertAdded(ctx, o, c, others)
	if err != nil {
		return nil, err
	}
	if len(added) > 0 {
		if err = o.appendEvent(ctx, workspace, chat, EventMemberJoined,
			memberEventData{Users: added, By: &actor.User}, nil, nil); err != nil {
			return nil, err
		}
		if err = o.systemMessage(
			ctx,
			c,
			SystemData{Event: SystemMembersAdded, Users: added, By: &actor.User},
		); err != nil {
			return nil, err
		}
		if err = i.logAdminAction(ctx, o, c, m, actor, repository.AdminLogActionUpdate, "add_members"); err != nil {
			return nil, err
		}
	}
	if err = o.commit(ctx); err != nil {
		return nil, err
	}
	return added, nil
}

// Join makes the actor a member. Anyone joins a public channel they are
// not banned from; workspace admins also join closed channels and groups
// (recorded in the admin log), never private chats.
func (i *Instance) Join(
	ctx context.Context,
	workspace, chat types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) (ChatWithMember, error) {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return ChatWithMember{}, err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return ChatWithMember{}, err
	}
	if m == nil {
		if err = i.join(ctx, o, c, actor); err != nil {
			return ChatWithMember{}, err
		}
	}
	if err = o.commit(ctx); err != nil {
		return ChatWithMember{}, err
	}
	return i.Get(ctx, workspace, chat, actor)
}

// join adds the actor to a chat they may join.
func (i *Instance) join(ctx context.Context, o *op, c *Chat, actor Actor) error {
	if err := i.checkCanJoin(ctx, o, c, actor); err != nil {
		return err
	}
	users := []types.IDV7{actor.User}
	if err := i.addMembers(ctx, o, c.Workspace, c.ID, users, repository.ChatMemberRoleMember); err != nil {
		return err
	}
	if err := o.appendEvent(
		ctx,
		c.Workspace,
		c.ID,
		EventMemberJoined,
		memberEventData{Users: users},
		nil,
		nil,
	); err != nil {
		return err
	}
	if err := o.systemMessage(ctx, c, SystemData{Event: SystemMemberJoined, Users: users}); err != nil {
		return err
	}
	if c.Kind == repository.ChatKindChannel && c.Visibility == repository.ChatVisibilityPublic {
		return nil
	}
	return i.logAdminAction(ctx, o, c, nil, actor, repository.AdminLogActionRead, "join")
}

// Leave removes the actor from a channel or a group. The last admin of a
// channel with other members must name another admin first.
func (i *Instance) Leave(ctx context.Context, workspace, chat types.IDV7, actor Actor, tx ...pgx.Tx) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return err
	}
	if m == nil {
		return ErrNotMember
	}
	if c.Kind == repository.ChatKindDirect {
		return ErrNotEditable
	}
	if c.IsDefault {
		return ErrDefaultChannel
	}
	if err = i.checkNotLastAdmin(ctx, o, c, m); err != nil {
		return err
	}
	if err = i.removeMember(ctx, o, c, actor.User, nil); err != nil {
		return err
	}
	return o.commit(ctx)
}

// RemoveMember removes someone from a chat the actor manages.
func (i *Instance) RemoveMember(
	ctx context.Context,
	workspace, chat, user types.IDV7,
	actor Actor,
	tx ...pgx.Tx,
) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return err
	}
	if c.IsDefault {
		return ErrDefaultChannel
	}
	if !canManage(c, m, actor) {
		return ErrForbidden
	}
	target, err := i.membership(ctx, o.q, workspace, chat, user)
	if err != nil {
		return err
	}
	if target == nil {
		return ErrNotMember
	}
	if err = i.checkNotLastAdmin(ctx, o, c, target); err != nil {
		return err
	}
	if err = i.removeMember(ctx, o, c, user, &actor.User); err != nil {
		return err
	}
	if err = i.logAdminAction(ctx, o, c, m, actor, repository.AdminLogActionUpdate, "remove_member",
		"user", user.String()); err != nil {
		return err
	}
	return o.commit(ctx)
}

// SetRole changes the role of a channel member. The last admin of a
// channel with other members keeps the role.
func (i *Instance) SetRole(
	ctx context.Context,
	workspace, chat, user types.IDV7,
	role repository.ChatMemberRole,
	actor Actor,
	tx ...pgx.Tx,
) (Member, error) {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return Member{}, err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return Member{}, err
	}
	if c.Kind != repository.ChatKindChannel {
		return Member{}, ErrNotEditable
	}
	if !canManage(c, m, actor) {
		return Member{}, ErrForbidden
	}
	target, err := i.membership(ctx, o.q, workspace, chat, user)
	if err != nil {
		return Member{}, err
	}
	if target == nil {
		return Member{}, ErrNotMember
	}
	if role != repository.ChatMemberRoleAdmin {
		if err = i.checkNotLastAdmin(ctx, o, c, target); err != nil {
			return Member{}, err
		}
	}
	row, err := o.q.UpdateChatMemberRole(ctx, &repository.UpdateChatMemberRoleParams{
		Role: role, Workspace: workspace, Chat: chat, UserID: user,
	})
	if err != nil {
		i.logger.Warn("failed to change chat member role", zap.Error(err))
		return Member{}, db.Error(err)
	}
	if err = o.appendEvent(ctx, workspace, chat, EventMemberUpdated,
		memberEventData{Users: []types.IDV7{user}, Role: string(role), By: &actor.User}, nil, nil); err != nil {
		return Member{}, err
	}
	if err = i.logAdminAction(ctx, o, c, m, actor, repository.AdminLogActionUpdate, "set_role",
		"user", user.String(), "role", string(role)); err != nil {
		return Member{}, err
	}
	if err = o.commit(ctx); err != nil {
		return Member{}, err
	}
	return memberFromDB(row), nil
}

// Ban removes someone from a channel and prevents them from joining again.
func (i *Instance) Ban(ctx context.Context, workspace, chat, user types.IDV7, actor Actor, tx ...pgx.Tx) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return err
	}
	if c.Kind != repository.ChatKindChannel {
		return ErrNotEditable
	}
	if c.IsDefault {
		return ErrDefaultChannel
	}
	if !canManage(c, m, actor) {
		return ErrForbidden
	}
	target, err := i.membership(ctx, o.q, workspace, chat, user)
	if err != nil {
		return err
	}
	if target != nil {
		if err = i.checkNotLastAdmin(ctx, o, c, target); err != nil {
			return err
		}
		if err = i.removeMember(ctx, o, c, user, &actor.User); err != nil {
			return err
		}
	}
	if err = o.q.InsertChatBan(ctx, &repository.InsertChatBanParams{
		Workspace: workspace, Chat: chat, UserID: user, BannedBy: types.NewNullIDV7FromIDV7(&actor.User),
	}); err != nil {
		i.logger.Warn("failed to ban from chat", zap.Error(err))
		return db.Error(err)
	}
	if err = i.logAdminAction(ctx, o, c, m, actor, repository.AdminLogActionUpdate, "ban",
		"user", user.String()); err != nil {
		return err
	}
	return o.commit(ctx)
}

// Unban lets a banned user join again.
func (i *Instance) Unban(ctx context.Context, workspace, chat, user types.IDV7, actor Actor, tx ...pgx.Tx) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, chat, actor)
	if err != nil {
		return err
	}
	if !canManage(c, m, actor) {
		return ErrForbidden
	}
	if _, err = o.q.DeleteChatBan(
		ctx,
		&repository.DeleteChatBanParams{Workspace: workspace, Chat: chat, UserID: user},
	); err != nil {
		i.logger.Warn("failed to unban from chat", zap.Error(err))
		return db.Error(err)
	}
	if err = i.logAdminAction(ctx, o, c, m, actor, repository.AdminLogActionUpdate, "unban",
		"user", user.String()); err != nil {
		return err
	}
	return o.commit(ctx)
}

// ListBans lists the bans of a channel, most recent first, for those who
// can ban: its admins and workspace admins.
func (i *Instance) ListBans(
	ctx context.Context,
	workspace, chat types.IDV7,
	actor Actor,
	offset, limit int32,
) ([]Ban, int64, error) {
	c, err := i.Get(ctx, workspace, chat, actor)
	if err != nil {
		return nil, 0, err
	}
	if c.Kind != repository.ChatKindChannel {
		return nil, 0, ErrNotEditable
	}
	if !canManage(&c.Chat, c.Membership, actor) {
		return nil, 0, ErrForbidden
	}
	q := i.db.Read().GetRepository()
	rows, err := q.SelectChatBans(ctx, &repository.SelectChatBansParams{
		Workspace: workspace,
		Chat:      chat,
		SkipRows:  offset,
		MaxRows:   limit,
	})
	if err != nil {
		i.logger.Warn("failed to list chat bans", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	total, err := q.CountChatBans(ctx, &repository.CountChatBansParams{Workspace: workspace, Chat: chat})
	if err != nil {
		i.logger.Warn("failed to count chat bans", zap.Error(err))
		return nil, 0, db.Error(err)
	}
	out := make([]Ban, 0, len(rows))
	for _, r := range rows {
		out = append(out, Ban{User: r.User, BannedBy: idPTR(r.BannedBy), CreatedAt: r.CreatedAt})
	}
	return out, total, nil
}

// UpdatePrefs changes the actor's own preferences for a chat (notify,
// mute, hidden). The change goes to the actor's other devices only.
func (i *Instance) UpdatePrefs(
	ctx context.Context,
	workspace, chat types.IDV7,
	actor Actor,
	p PrefsParams,
	tx ...pgx.Tx,
) (Member, error) {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return Member{}, err
	}
	defer o.rollback(ctx)

	if p.Hidden != nil && *p.Hidden {
		if err = i.refuseHidingDefault(ctx, o, workspace, chat); err != nil {
			return Member{}, err
		}
	}
	muted := p.Muted
	if muted == nil && p.MutedUntil != nil {
		muted = new(true)
	}
	params := &repository.UpdateChatMemberPrefsParams{
		Muted:      db.FromBoolPTR(muted),
		MutedUntil: db.FromTimePTR(p.MutedUntil),
		Hidden:     db.FromBoolPTR(p.Hidden),
		Workspace:  workspace,
		Chat:       chat,
		UserID:     actor.User,
	}
	if p.Notify != nil {
		params.Notify = repository.NullChatNotify{ChatNotify: *p.Notify, Valid: true}
	}
	row, err := o.q.UpdateChatMemberPrefs(ctx, params)
	if db.IsErrNotFound(err) {
		return Member{}, ErrNotMember
	}
	if err != nil {
		i.logger.Warn("failed to update chat preferences", zap.Error(err))
		return Member{}, db.Error(err)
	}
	m := memberFromDB(row)
	if err = o.appendEvent(ctx, workspace, chat, EventMemberUpdated, m, []types.IDV7{actor.User}, nil); err != nil {
		return Member{}, err
	}
	if err = o.commit(ctx); err != nil {
		return Member{}, err
	}
	return m, nil
}

// removeMember deletes a membership and logs the departure; the removed
// user still gets the event. A private chat left with pending members only
// restarts its MLS group.
func (i *Instance) removeMember(ctx context.Context, o *op, c *Chat, user types.IDV7, by *types.IDV7) error {
	if _, err := o.q.DeleteChatMember(ctx, &repository.DeleteChatMemberParams{
		Workspace: c.Workspace, Chat: c.ID, UserID: user,
	}); err != nil {
		i.logger.Warn("failed to remove chat member", zap.Error(err))
		return db.Error(err)
	}
	// Their devices get nothing more of a private chat; a member's client
	// then commits the removal from the MLS group.
	if c.Visibility == repository.ChatVisibilityPrivate {
		if err := o.q.DeleteChatMLSUserWelcomes(ctx, &repository.DeleteChatMLSUserWelcomesParams{
			Workspace: c.Workspace, Chat: c.ID, UserID: user,
		}); err != nil {
			i.logger.Warn("failed to drop MLS welcomes", zap.Error(err))
			return db.Error(err)
		}
	}
	users := []types.IDV7{user}
	if err := o.appendEvent(ctx, c.Workspace, c.ID, EventMemberLeft,
		memberEventData{Users: users, By: by}, nil, users); err != nil {
		return err
	}
	notice := SystemData{Event: SystemMemberLeft, Users: users}
	if by != nil {
		notice = SystemData{Event: SystemMemberRemoved, Users: users, By: by}
	}
	if err := o.systemMessage(ctx, c, notice); err != nil {
		return err
	}
	// Without an active member left, nobody can commit the departure: the
	// group restarts.
	return i.restartIfOrphaned(ctx, o, c, nil, restartMemberLeft)
}

// insertAdded adds people as members of a chat; pending in a private one,
// a request until an admin's client adds their devices. Returns the users
// actually added.
func (i *Instance) insertAdded(ctx context.Context, o *op, c *Chat, users []types.IDV7) ([]types.IDV7, error) {
	var added []types.IDV7
	var err error
	if c.Visibility == repository.ChatVisibilityPrivate {
		added, err = o.q.InsertPendingChatMembers(ctx, &repository.InsertPendingChatMembersParams{
			Workspace: c.Workspace, Chat: c.ID, Role: repository.ChatMemberRoleMember, Users: users,
		})
	} else {
		added, err = o.q.InsertChatMembers(ctx, &repository.InsertChatMembersParams{
			Workspace: c.Workspace, Chat: c.ID, Role: repository.ChatMemberRoleMember, Users: users,
		})
	}
	if err != nil {
		i.logger.Warn("failed to add chat members", zap.Error(err))
		return nil, db.Error(err)
	}
	return added, nil
}

// checkCanAdd checks that the actor may add `count` people to a chat.
func (i *Instance) checkCanAdd(ctx context.Context, o *op, c *Chat, m *Member, actor Actor, count int) error {
	if !writable(c) {
		return ErrReadOnly
	}
	switch c.Kind {
	case repository.ChatKindChannel:
		if canManage(c, m, actor) ||
			(active(m) && (c.MembersCanInvite || c.Visibility == repository.ChatVisibilityPublic)) {
			return nil
		}
		return ErrForbidden
	case repository.ChatKindGroup:
		if !active(m) && !actor.WorkspaceAdmin {
			return ErrNotMember
		}
		counts, err := o.q.CountChatMembers(ctx, &repository.CountChatMembersParams{Workspace: c.Workspace, Chat: c.ID})
		if err != nil {
			i.logger.Warn("failed to count chat members", zap.Error(err))
			return db.Error(err)
		}
		return i.checkGroupSize(ctx, c.Workspace, int(counts.Members)+count)
	case repository.ChatKindDirect, repository.ChatKindTopic:
		return ErrNotEditable
	}
	return ErrNotEditable
}

// checkCanJoin checks that the actor may join a chat on their own.
func (i *Instance) checkCanJoin(ctx context.Context, o *op, c *Chat, actor Actor) error {
	if !writable(c) {
		return ErrReadOnly
	}
	if c.Kind == repository.ChatKindDirect || c.Kind == repository.ChatKindTopic {
		return ErrNotEditable
	}
	if c.Visibility == repository.ChatVisibilityPrivate {
		return ErrForbidden
	}
	if c.Kind == repository.ChatKindChannel && c.Visibility == repository.ChatVisibilityPublic {
		return i.checkNotBanned(ctx, o, c.Workspace, c.ID, actor.User)
	}
	if !actor.WorkspaceAdmin {
		return ErrForbidden
	}
	return nil
}

func (i *Instance) checkNotBanned(ctx context.Context, o *op, workspace, chat, user types.IDV7) error {
	banned, err := o.q.IsChatBanned(ctx, &repository.IsChatBannedParams{Workspace: workspace, Chat: chat, UserID: user})
	if err != nil {
		i.logger.Warn("failed to check chat ban", zap.Error(err))
		return db.Error(err)
	}
	if banned {
		return ErrBanned
	}
	return nil
}

// checkNotLastAdmin refuses removing the admin role from the last admin of
// a channel that has other members.
func (i *Instance) checkNotLastAdmin(ctx context.Context, o *op, c *Chat, target *Member) error {
	if c.Kind != repository.ChatKindChannel || !isChatAdmin(target) {
		return nil
	}
	counts, err := o.q.CountChatMembers(ctx, &repository.CountChatMembersParams{Workspace: c.Workspace, Chat: c.ID})
	if err != nil {
		i.logger.Warn("failed to count chat members", zap.Error(err))
		return db.Error(err)
	}
	if counts.Admins <= 1 && counts.Members > 1 {
		return ErrLastAdmin
	}
	return nil
}
