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
//
// Events may be handled late, twice or out of order: one their membership
// no longer agrees with changes nothing, its opposite has the last word.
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
	current, err := i.updateDirectChats(ctx, o, workspace, user, present)
	if err != nil {
		return err
	}
	if present && current {
		if err = i.joinDefault(ctx, o, workspace, user); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

// OnWorkspaceBotAdded follows the bot of an integration joining a
// workspace, or coming back with its integration: its direct chats open
// again as a person's do (see [Instance.OnWorkspaceMemberChanged]), but it
// is not put in the default channel.
func (i *Instance) OnWorkspaceBotAdded(ctx context.Context, workspace, bot types.IDV7, tx ...pgx.Tx) error {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if _, err = i.updateDirectChats(ctx, o, workspace, bot, true); err != nil {
		return err
	}
	return o.commit(ctx)
}

// updateDirectChats closes the direct chats of a user who left a
// workspace, or opens again those of a user who is back (`present`), and
// tells their members. It returns false, changing nothing, when their
// membership is not, or no longer, what the event says.
//
// The membership stays locked until the transaction ends. Otherwise, a
// removal handled while the user is added back could close the chats after
// the addition was handled, and nothing would open them again.
func (i *Instance) updateDirectChats(
	ctx context.Context,
	o *op,
	workspace, user types.IDV7,
	present bool,
) (bool, error) {
	active, err := o.q.LockWorkspaceMembership(ctx, &repository.LockWorkspaceMembershipParams{
		Workspace: workspace, UserID: user,
	})
	// No row: their membership was erased, they are gone.
	if err != nil && !db.IsErrNotFound(err) {
		i.logger.Warn("failed to read a workspace membership", zap.Error(err))
		return false, db.Error(err)
	}
	if active != present {
		return false, nil
	}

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
		return false, db.Error(err)
	}
	for _, r := range rows {
		c := chatFromDB(r)
		members, membersErr := o.q.SelectChatMemberIDs(ctx, &repository.SelectChatMemberIDsParams{
			Workspace: workspace, Chat: c.ID,
		})
		if membersErr != nil {
			i.logger.Warn("failed to load direct chat members", zap.Error(membersErr))
			return false, db.Error(membersErr)
		}
		if err = o.appendEvent(ctx, workspace, c.ID, EventChatUpdated,
			chatCreatedData{chatSnapshot: snapshot(&c), Members: members}, nil, nil); err != nil {
			return false, err
		}
	}
	return true, nil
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
	if err := i.broker.RegisterHandler(handlerWorkspaceMembers, broker.ChannelNormal,
		messages.TypeWorkspaceAddedMember, i.onWorkspaceAddedMember); err != nil {
		return err
	}
	return i.broker.RegisterHandler(handlerWorkspaceMembers, broker.ChannelNormal,
		messages.TypeWorkspaceAddedBot, i.onWorkspaceAddedBot)
}

func (i *Instance) unregisterWorkspaceHandlers() {
	i.broker.UnregisterHandler(handlerWorkspaceMembers, broker.ChannelNormal, messages.TypeWorkspaceCreated)
	i.broker.UnregisterHandler(handlerWorkspaceMembers, broker.ChannelNormal, messages.TypeWorkspaceRemovedMember)
	i.broker.UnregisterHandler(handlerWorkspaceMembers, broker.ChannelNormal, messages.TypeWorkspaceAddedMember)
	i.broker.UnregisterHandler(handlerWorkspaceMembers, broker.ChannelNormal, messages.TypeWorkspaceAddedBot)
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

func (i *Instance) onWorkspaceAddedBot(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.WorkspaceAddedBot](env)
	if err != nil {
		return err
	}
	return i.OnWorkspaceBotAdded(ctx, msg.WorkspaceID, msg.UserID, tx)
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
