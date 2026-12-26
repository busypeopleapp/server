package chats

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// handlerWorkspaceMembers names the handlers following workspace
// memberships. They run once per event, on the normal channel, in the
// broker's transaction.
const handlerWorkspaceMembers = "chats_workspace_members"

// OnWorkspaceMemberChanged follows a user leaving (`present` false) or
// joining a workspace: their direct chats there become read-only when
// they leave, and open again when they come back, if the other person is
// still there. Joining, they are put in the workspace's default channel.
func (i *Instance) OnWorkspaceMemberChanged(
	ctx context.Context,
	workspace, user types.IDV7,
	present bool,
	tx ...pgx.Tx,
) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	var rows []*repository.Chat
	if present {
		rows, err = o.q.ReopenUserDirectChats(ctx, &repository.ReopenUserDirectChatsParams{
			Workspace: workspace, UserID: user,
		})
	} else {
		rows, err = o.q.CloseUserDirectChats(ctx, &repository.CloseUserDirectChatsParams{
			Workspace: workspace, UserID: user,
		})
	}
	if err != nil {
		i.logger.Warn("failed to change the state of direct chats", zap.Error(err))
		return db.Error(err)
	}
	for _, r := range rows {
		c := chatFromDB(r)
		members, membersErr := o.q.SelectChatMemberIDs(ctx, &repository.SelectChatMemberIDsParams{
			Workspace: workspace, Chat: c.ID,
		})
		if membersErr != nil {
			i.logger.Warn("failed to load direct chat members", zap.Error(membersErr))
			return db.Error(membersErr)
		}
		if err = o.appendEvent(ctx, workspace, c.ID, EventChatUpdated,
			chatCreatedData{chatSnapshot: snapshot(&c), Members: members}, nil, nil); err != nil {
			return err
		}
	}
	if present {
		if err = i.joinDefault(ctx, o, workspace, user); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

func (i *Instance) registerWorkspaceHandlers() error {
	if err := i.broker.RegisterHandler(handlerWorkspaceMembers, broker.ChannelNormal,
		messages.TypeWorkspaceCreated, i.onWorkspaceCreated); err != nil {
		return err
	}
	if err := i.broker.RegisterHandler(handlerWorkspaceMembers, broker.ChannelNormal,
		messages.TypeWorkspaceRemovedMember, i.onWorkspaceRemovedMember); err != nil {
		return err
	}
	return i.broker.RegisterHandler(handlerWorkspaceMembers, broker.ChannelNormal,
		messages.TypeWorkspaceAddedMember, i.onWorkspaceAddedMember)
}

func (i *Instance) unregisterWorkspaceHandlers() {
	i.broker.UnregisterHandler(handlerWorkspaceMembers, broker.ChannelNormal, messages.TypeWorkspaceCreated)
	i.broker.UnregisterHandler(handlerWorkspaceMembers, broker.ChannelNormal, messages.TypeWorkspaceRemovedMember)
	i.broker.UnregisterHandler(handlerWorkspaceMembers, broker.ChannelNormal, messages.TypeWorkspaceAddedMember)
}

func (i *Instance) onWorkspaceRemovedMember(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceRemovedMember](env)
	if err != nil {
		return err
	}
	if err = i.removeMemberBots(ctx, tx, msg.WorkspaceID, msg.UserID); err != nil {
		return err
	}
	return i.OnWorkspaceMemberChanged(ctx, msg.WorkspaceID, msg.UserID, false, tx)
}

func (i *Instance) onWorkspaceAddedMember(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceAddedMember](env)
	if err != nil {
		return err
	}
	return i.OnWorkspaceMemberChanged(ctx, msg.WorkspaceID, msg.UserID, true, tx)
}

// onWorkspaceCreated gives a new workspace its default channel.
func (i *Instance) onWorkspaceCreated(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceCreated](env)
	if err != nil {
		return err
	}
	o, err := i.begin(ctx, []pgx.Tx{tx})
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if _, err = i.ensureDefault(ctx, o, msg.WorkspaceID); err != nil {
		return err
	}
	return o.commit(ctx)
}
