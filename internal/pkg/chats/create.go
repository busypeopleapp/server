package chats

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// CreateChannelParams describes a new channel. `Members` are added beside
// the creator, who becomes its admin.
type CreateChannelParams struct {
	Workspace        types.IDV7
	Name             string
	Description      string
	Visibility       repository.ChatVisibility
	MembersCanInvite bool
	Members          []types.IDV7
	Actor            Actor
}

// CreateGroupParams describes a new group: the creator and `Members`, 3
// people at least. Groups are private (end-to-end encrypted).
type CreateGroupParams struct {
	Workspace types.IDV7
	Name      string
	Members   []types.IDV7
	Actor     Actor
}

// chatCreatedData is the data of a chat.created event, and of a direct
// chat's chat.updated event: members let each recipient get its `peer`.
type chatCreatedData struct {
	chatSnapshot

	Members []types.IDV7 `json:"members"`
}

// CreateChannel creates a channel. Workspace admins only. In a private
// channel, the members are pending until the creator's client adds them to
// its MLS group.
func (i *Instance) CreateChannel(ctx context.Context, p CreateChannelParams, tx ...pgx.Tx) (ChatWithMember, error) {
	if !p.Actor.WorkspaceAdmin {
		return ChatWithMember{}, ErrForbidden
	}
	name, err := cleanName(p.Name, true)
	if err != nil {
		return ChatWithMember{}, err
	}
	if err = checkDescription(p.Description); err != nil {
		return ChatWithMember{}, err
	}
	switch p.Visibility {
	case repository.ChatVisibilityPublic, repository.ChatVisibilityClosed:
	case repository.ChatVisibilityPrivate:
		if err = i.checkPrivateAllowed(ctx, p.Workspace, p.Actor.User); err != nil {
			return ChatWithMember{}, err
		}
	default:
		return ChatWithMember{}, ErrInvalidVisibility
	}
	others, err := i.otherMembers(ctx, p.Workspace, p.Actor.User, p.Members)
	if err != nil {
		return ChatWithMember{}, err
	}
	if p.Visibility == repository.ChatVisibilityPrivate {
		if err = i.refuseBots(ctx, others); err != nil {
			return ChatWithMember{}, err
		}
	}
	return i.create(ctx, createParams{
		chat: &repository.InsertChatParams{
			Workspace:        p.Workspace,
			Kind:             repository.ChatKindChannel,
			Visibility:       p.Visibility,
			Name:             db.FromString(name),
			Description:      db.NullString(p.Description),
			CreatedBy:        types.NewNullIDV7FromIDV7(&p.Actor.User),
			MembersCanInvite: p.MembersCanInvite,
		},
		actor:     p.Actor,
		actorRole: repository.ChatMemberRoleAdmin,
		others:    others,
		pending:   p.Visibility == repository.ChatVisibilityPrivate,
	}, tx...)
}

// CreateGroup creates a group, private: the others are pending until the
// creator's client adds them to its MLS group. Any workspace member with an
// end-to-end encryption identity can, where the workspace allows private
// chats.
func (i *Instance) CreateGroup(ctx context.Context, p CreateGroupParams, tx ...pgx.Tx) (ChatWithMember, error) {
	name, err := cleanName(p.Name, false)
	if err != nil {
		return ChatWithMember{}, err
	}
	others, err := i.otherMembers(ctx, p.Workspace, p.Actor.User, p.Members)
	if err != nil {
		return ChatWithMember{}, err
	}
	if err = i.refuseBots(ctx, others); err != nil {
		return ChatWithMember{}, err
	}
	if err = i.checkGroupSize(ctx, p.Workspace, len(others)+1); err != nil {
		return ChatWithMember{}, err
	}
	if err = i.checkPrivateAllowed(ctx, p.Workspace, p.Actor.User); err != nil {
		return ChatWithMember{}, err
	}
	return i.create(ctx, createParams{
		chat: &repository.InsertChatParams{
			Workspace:  p.Workspace,
			Kind:       repository.ChatKindGroup,
			Visibility: repository.ChatVisibilityPrivate,
			Name:       db.NullString(name),
			CreatedBy:  types.NewNullIDV7FromIDV7(&p.Actor.User),
		},
		actor:     p.Actor,
		actorRole: repository.ChatMemberRoleMember,
		others:    others,
		pending:   true,
	}, tx...)
}

// OpenDirect returns the direct chat of the actor and `other`, creating it
// the first time. Direct chats are private: `other` stays pending until the
// actor's client adds their devices to the MLS group. With oneself, it is
// a chat of one member (notes to self), whose peer is the actor. Creating one needs
// the actor's end-to-end encryption identity, where the workspace allows
// private chats. With an integration's bot, whoever of the two opens it, it
// is not encrypted (a bot holds no keys): closed, both members active at
// once, and open to anyone but another bot (ErrBotInPrivate). A direct chat the actor hid shows
// again.
func (i *Instance) OpenDirect(
	ctx context.Context,
	workspace types.IDV7,
	actor Actor,
	other types.IDV7,
	tx ...pgx.Tx,
) (ChatWithMember, error) {
	if err := i.requireWorkspaceMember(ctx, workspace, other); err != nil {
		return ChatWithMember{}, err
	}
	withBot, err := i.directWithBot(ctx, actor, other)
	if err != nil {
		return ChatWithMember{}, err
	}
	if !withBot {
		if err = i.checkPrivateAllowed(ctx, workspace, actor.User); err != nil {
			return ChatWithMember{}, err
		}
	}
	o, err := i.begin(ctx, tx)
	if err != nil {
		return ChatWithMember{}, err
	}
	defer o.rollback(ctx)

	key := directKey(actor.User, other)
	row, err := insertDirect(ctx, o, withBot, &repository.InsertDirectChatParams{
		Workspace: workspace,
		CreatedBy: types.NewNullIDV7FromIDV7(&actor.User),
		DirectKey: key,
	})
	created := false
	switch {
	case db.IsErrNotFound(err):
		// It exists: show it again to the actor.
		if row, err = i.showDirect(ctx, o, workspace, key, actor.User); err != nil {
			return ChatWithMember{}, err
		}
	case err != nil:
		i.logger.Warn("failed to create direct chat", zap.Error(err))
		return ChatWithMember{}, db.Error(err)
	default:
		created = true
		if err = i.startDirect(ctx, o, row, actor.User, other, withBot); err != nil {
			return ChatWithMember{}, err
		}
	}
	if err = o.commit(ctx); err != nil {
		return ChatWithMember{}, err
	}
	if created {
		ChatsCreatedTotal.Inc("direct")
	}
	return i.Get(ctx, workspace, row.ID, actor)
}

// insertDirect creates a direct chat, not encrypted with a bot; no row
// when it exists.
func insertDirect(ctx context.Context, o *op, withBot bool, p *repository.InsertDirectChatParams) (
	*repository.Chat,
	error,
) {
	if withBot {
		return o.q.InsertBotDirectChat(ctx, (*repository.InsertBotDirectChatParams)(p))
	}
	return o.q.InsertDirectChat(ctx, p)
}

// startDirect adds a new direct chat's members and tells them: the actor,
// and the other pending, or active at once when a bot.
func (i *Instance) startDirect(
	ctx context.Context,
	o *op,
	row *repository.Chat,
	actor, other types.IDV7,
	withBot bool,
) error {
	if err := i.addMembers(
		ctx,
		o,
		row.Workspace,
		row.ID,
		[]types.IDV7{actor},
		repository.ChatMemberRoleMember,
	); err != nil {
		return err
	}
	members := []types.IDV7{actor}
	if other != actor {
		var err error
		if withBot {
			err = i.addMembers(ctx, o, row.Workspace, row.ID, []types.IDV7{other}, repository.ChatMemberRoleMember)
		} else {
			err = i.addPending(ctx, o, row.Workspace, row.ID, []types.IDV7{other})
		}
		if err != nil {
			return err
		}
		members = append(members, other)
	}
	c := chatFromDB(row)
	return o.appendEvent(ctx, row.Workspace, row.ID, EventChatCreated,
		chatCreatedData{chatSnapshot: snapshot(&c), Members: members}, nil, nil)
}

type createParams struct {
	chat      *repository.InsertChatParams
	actor     Actor
	actorRole repository.ChatMemberRole
	others    []types.IDV7
	// pending adds the others pending: a private chat.
	pending bool
}

func (i *Instance) create(ctx context.Context, p createParams, tx ...pgx.Tx) (ChatWithMember, error) {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return ChatWithMember{}, err
	}
	defer o.rollback(ctx)

	row, err := o.q.InsertChat(ctx, p.chat)
	if db.IsUniqueViolation(err) {
		return ChatWithMember{}, ErrNameUsed
	}
	if err != nil {
		i.logger.Warn("failed to create chat", zap.Error(err))
		return ChatWithMember{}, db.Error(err)
	}
	ws := p.chat.Workspace
	if err = i.addMembers(ctx, o, ws, row.ID, []types.IDV7{p.actor.User}, p.actorRole); err != nil {
		return ChatWithMember{}, err
	}
	if p.pending {
		err = i.addPending(ctx, o, ws, row.ID, p.others)
	} else {
		err = i.addMembers(ctx, o, ws, row.ID, p.others, repository.ChatMemberRoleMember)
	}
	if err != nil {
		return ChatWithMember{}, err
	}
	c := chatFromDB(row)
	members := append([]types.IDV7{p.actor.User}, p.others...)
	if err = o.appendEvent(ctx, ws, row.ID, EventChatCreated,
		chatCreatedData{chatSnapshot: snapshot(&c), Members: members}, nil, nil); err != nil {
		return ChatWithMember{}, err
	}
	if err = o.commit(ctx); err != nil {
		return ChatWithMember{}, err
	}
	ChatsCreatedTotal.Inc(string(p.chat.Kind))
	return i.Get(ctx, ws, row.ID, p.actor)
}

// addMembers inserts members with a role, returning nothing for users who
// already were members.
func (i *Instance) addMembers(
	ctx context.Context,
	o *op,
	workspace, chat types.IDV7,
	users []types.IDV7,
	role repository.ChatMemberRole,
) error {
	if len(users) == 0 {
		return nil
	}
	if _, err := o.q.InsertChatMembers(ctx, &repository.InsertChatMembersParams{
		Workspace: workspace,
		Chat:      chat,
		Role:      role,
		Users:     users,
	}); err != nil {
		i.logger.Warn("failed to add chat members", zap.Error(err))
		return db.Error(err)
	}
	return nil
}

// otherMembers deduplicates `users`, drops the actor and checks that each
// is a member of the workspace.
func (i *Instance) otherMembers(
	ctx context.Context,
	workspace, actor types.IDV7,
	users []types.IDV7,
) ([]types.IDV7, error) {
	out := make([]types.IDV7, 0, len(users))
	for _, u := range users {
		if u == actor || slices.Contains(out, u) {
			continue
		}
		if err := i.requireWorkspaceMember(ctx, workspace, u); err != nil {
			return nil, err
		}
		out = append(out, u)
	}
	return out, nil
}

// directWithBot tells whether a direct chat has an integration's bot in it,
// either of the two, refusing one between two bots.
func (i *Instance) directWithBot(ctx context.Context, actor Actor, other types.IDV7) (bool, error) {
	if other == actor.User {
		return false, nil
	}
	usr, err := i.users.Get(ctx, other)
	if err != nil {
		return false, fmt.Errorf("failed to read a chat member: %w", err)
	}
	if usr.Bot() && actor.Bot {
		return false, ErrBotInPrivate
	}
	return usr.Bot() || actor.Bot, nil
}

// refuseBots refuses integrations' bots among users joining a private
// chat: a bot holds no encryption keys.
func (i *Instance) refuseBots(ctx context.Context, users []types.IDV7) error {
	for _, u := range users {
		usr, err := i.users.Get(ctx, u)
		if err != nil {
			return fmt.Errorf("failed to read a chat member: %w", err)
		}
		if usr.Bot() {
			return ErrBotInPrivate
		}
	}
	return nil
}

func (i *Instance) requireWorkspaceMember(ctx context.Context, workspace, user types.IDV7) error {
	ok, err := i.workspaces.IsMember(ctx, workspace, user)
	if err != nil {
		return fmt.Errorf("failed to check workspace membership: %w", err)
	}
	if !ok {
		return ErrNotWorkspaceMember
	}
	return nil
}

// checkGroupSize checks a group's size against the workspace limit.
func (i *Instance) checkGroupSize(ctx context.Context, workspace types.IDV7, size int) error {
	maxSize, err := i.workspaceSettings.Int(ctx, workspace, WorkspaceGroupMaxMembers)
	if err != nil {
		return fmt.Errorf("failed to read the group size limit: %w", err)
	}
	if size < MinGroupMembers || int64(size) > maxSize {
		return ErrGroupSize
	}
	return nil
}
