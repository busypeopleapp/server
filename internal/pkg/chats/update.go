package chats

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// UpdateParams is a partial update of a chat: nil fields are left
// unchanged.
type UpdateParams struct {
	Name             *string
	Description      *string
	Visibility       *repository.ChatVisibility
	MembersCanInvite *bool
	Archived         *bool
	Actor            Actor
}

// Update changes a chat. Channels: channel admins and workspace admins.
// Groups: any member renames them, workspace admins archive them. Direct
// chats and topics cannot be changed here.
func (i *Instance) Update(
	ctx context.Context,
	workspace, id types.IDV7,
	p UpdateParams,
	tx ...pgx.Tx,
) (ChatWithMember, error) {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return ChatWithMember{}, err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, id, p.Actor)
	if err != nil {
		return ChatWithMember{}, err
	}
	if c.IsDefault && (p.Archived != nil && *p.Archived ||
		p.Visibility != nil && *p.Visibility != repository.ChatVisibilityPublic) {
		return ChatWithMember{}, ErrDefaultChannel
	}
	params, err := i.updateParams(c, m, p)
	if err != nil {
		return ChatWithMember{}, err
	}
	row, err := o.q.UpdateChat(ctx, params)
	if db.IsUniqueViolation(err) {
		return ChatWithMember{}, ErrNameUsed
	}
	if err != nil {
		i.logger.Warn("failed to update chat", zap.Error(err))
		return ChatWithMember{}, db.Error(err)
	}
	updated := chatFromDB(row)
	if err = o.appendEvent(ctx, workspace, id, EventChatUpdated, snapshot(&updated), nil, nil); err != nil {
		return ChatWithMember{}, err
	}
	if err = o.updateSystemMessages(ctx, c, &updated, p.Actor.User); err != nil {
		return ChatWithMember{}, err
	}
	if err = i.logAdminAction(ctx, o, c, m, p.Actor, repository.AdminLogActionUpdate, "update"); err != nil {
		return ChatWithMember{}, err
	}
	if err = o.commit(ctx); err != nil {
		return ChatWithMember{}, err
	}
	return i.Get(ctx, workspace, id, p.Actor)
}

// Delete deletes a channel or a group with everything in it, its files and
// their bytes included. Channel admins and workspace admins delete
// channels; workspace admins delete groups.
func (i *Instance) Delete(ctx context.Context, workspace, id types.IDV7, actor Actor, tx ...pgx.Tx) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	c, m, err := i.lock(ctx, o, workspace, id, actor)
	if err != nil {
		return err
	}
	if c.Kind == repository.ChatKindDirect || c.Kind == repository.ChatKindTopic {
		return ErrNotEditable
	}
	if c.IsDefault {
		return ErrDefaultChannel
	}
	if !canManage(c, m, actor) {
		return ErrForbidden
	}
	members, err := o.q.SelectChatMemberIDs(ctx, &repository.SelectChatMemberIDsParams{Workspace: workspace, Chat: id})
	if err != nil {
		i.logger.Warn("failed to load chat members", zap.Error(err))
		return db.Error(err)
	}
	fileIDs, err := o.q.SelectChatFileIDs(ctx, &repository.SelectChatFileIDsParams{Workspace: workspace, Chat: id})
	if err != nil {
		i.logger.Warn("failed to list chat files", zap.Error(err))
		return db.Error(err)
	}
	if len(fileIDs) > 0 {
		// The bytes go once the deletion is committed; the orphan sweep
		// retries what fails, or what a caller's transaction skips.
		o.after = append(o.after, func(ctx context.Context) {
			i.deleteFiles(context.WithoutCancel(ctx), fileIDs)
		})
	}
	if _, err = o.q.DeleteChat(ctx, &repository.DeleteChatParams{Workspace: workspace, ID: id}); err != nil {
		i.logger.Warn("failed to delete chat", zap.Error(err))
		return db.Error(err)
	}
	if len(members) > 0 {
		// The change log goes with the chat: this event has no seq.
		if err = o.publish(ctx, workspace, id, 0, EventChatDeleted, []byte("{}"), members, nil); err != nil {
			return err
		}
	}
	if err = i.logAdminAction(ctx, o, c, m, actor, repository.AdminLogActionDelete, "delete"); err != nil {
		return err
	}
	return o.commit(ctx)
}

// updateParams checks an update against the chat's kind and the actor's
// rights, and builds the query parameters.
//
//nolint:gocognit // one rule per field and kind
func (i *Instance) updateParams(c *Chat, m *Member, p UpdateParams) (*repository.UpdateChatParams, error) {
	out := &repository.UpdateChatParams{Workspace: c.Workspace, ID: c.ID}
	switch c.Kind {
	case repository.ChatKindDirect, repository.ChatKindTopic:
		return nil, ErrNotEditable
	case repository.ChatKindGroup:
		if p.Visibility != nil || p.MembersCanInvite != nil {
			return nil, ErrNotEditable
		}
		if !active(m) && !p.Actor.WorkspaceAdmin {
			return nil, ErrNotMember
		}
		if p.Archived != nil && !p.Actor.WorkspaceAdmin {
			return nil, ErrForbidden
		}
	case repository.ChatKindChannel:
		if !canManage(c, m, p.Actor) {
			return nil, ErrForbidden
		}
	}
	// An archived chat only accepts being unarchived.
	if !writable(c) && (p.Archived == nil || *p.Archived) {
		return nil, ErrReadOnly
	}
	if p.Name != nil {
		name, err := cleanName(*p.Name, c.Kind == repository.ChatKindChannel)
		if err != nil {
			return nil, err
		}
		out.Name = db.FromString(name)
	}
	if p.Description != nil {
		if err := checkDescription(*p.Description); err != nil {
			return nil, err
		}
		out.Description = db.FromString(*p.Description)
	}
	if p.Visibility != nil {
		if c.Visibility == repository.ChatVisibilityPrivate || *p.Visibility == repository.ChatVisibilityPrivate ||
			!p.Visibility.Valid() {
			return nil, ErrInvalidVisibility
		}
		out.Visibility = repository.NullChatVisibility{ChatVisibility: *p.Visibility, Valid: true}
	}
	if p.MembersCanInvite != nil {
		out.MembersCanInvite = db.FromBool(*p.MembersCanInvite)
	}
	if p.Archived != nil {
		state := repository.ChatStateOpen
		if *p.Archived {
			state = repository.ChatStateArchived
		}
		out.State = repository.NullChatState{ChatState: state, Valid: true}
	}
	return out, nil
}

// lock loads and locks a chat the actor can see, with the actor's
// membership.
func (i *Instance) lock(ctx context.Context, o *op, workspace, id types.IDV7, actor Actor) (*Chat, *Member, error) {
	row, err := o.q.SelectChatForUpdate(ctx, &repository.SelectChatForUpdateParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return nil, nil, ErrNoSuchChat
	}
	if err != nil {
		i.logger.Warn("failed to lock chat", zap.Error(err))
		return nil, nil, db.Error(err)
	}
	c := chatFromDB(row)
	m, err := i.membership(ctx, o.q, workspace, id, actor.User)
	if err != nil {
		return nil, nil, err
	}
	if !canSee(&c, m, actor) {
		return nil, nil, ErrNoSuchChat
	}
	if err = i.checkAvailable(ctx, &c); err != nil {
		return nil, nil, err
	}
	return &c, m, nil
}

// logAdminAction records an action a workspace admin performed with their
// workspace powers, on a chat they do not administer.
func (i *Instance) logAdminAction(
	ctx context.Context,
	o *op,
	c *Chat,
	m *Member,
	actor Actor,
	action repository.AdminLogAction,
	what string,
	details ...string,
) error {
	if !actor.WorkspaceAdmin || isChatAdmin(m) {
		return nil
	}
	//nolint:goconst // "kind" is also a metric label, in the generated handles.
	metadata := map[string]string{"action": what, "workspace": c.Workspace.String(), "kind": string(c.Kind)}
	for j := 0; j+1 < len(details); j += 2 {
		metadata[details[j]] = details[j+1]
	}
	if _, err := i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin:       &actor.User,
		Action:      action,
		SubjectType: repository.AdminLogSubjectTypeChat,
		SubjectID:   c.ID.String(),
		Metadata:    metadata,
	}, o.tx); err != nil {
		return fmt.Errorf("failed to record the admin action: %w", err)
	}
	return nil
}
