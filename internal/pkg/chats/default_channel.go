package chats

import (
	"context"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// MaxOpenDefaultMentions is how many members a workspace has at most for
// anyone to use @channel and @here in its default channel; beyond, only
// its admins.
const MaxOpenDefaultMentions = 1000

// EnsureDefaultChannel makes sure a workspace has its default channel,
// "General", with every active member in it: created (and its members
// added) the first time, then left as it is. Returns it.
func (i *Instance) EnsureDefaultChannel(ctx context.Context, workspace types.IDV7) (Chat, error) {
	o, err := i.begin(ctx, nil)
	if err != nil {
		return Chat{}, err
	}
	defer o.rollback(ctx)
	c, err := i.ensureDefault(ctx, o, workspace)
	if err != nil {
		return Chat{}, err
	}
	return c, o.commit(ctx)
}

// ensureDefault returns a workspace's default channel, creating it with
// its active members when it has none, which then get `chat.created`.
func (i *Instance) ensureDefault(ctx context.Context, o *op, workspace types.IDV7) (Chat, error) {
	row, err := o.q.InsertDefaultChannel(ctx, workspace)
	if db.IsErrNotFound(err) {
		existing, errGet := o.q.SelectDefaultChannel(ctx, workspace)
		if errGet != nil {
			i.logger.Warn("failed to read the default channel", zap.Error(errGet))
			return Chat{}, db.Error(errGet)
		}
		return chatFromDB(existing), nil
	}
	if err != nil {
		i.logger.Warn("failed to create the default channel", zap.Error(err))
		return Chat{}, db.Error(err)
	}
	c := chatFromDB(row)
	members, err := o.q.InsertDefaultChannelMembers(ctx, &repository.InsertDefaultChannelMembersParams{
		Workspace: workspace,
	})
	if err != nil {
		i.logger.Warn("failed to fill the default channel", zap.Error(err))
		return Chat{}, db.Error(err)
	}
	if err = o.appendEvent(ctx, workspace, c.ID, EventChatCreated,
		chatCreatedData{chatSnapshot: snapshot(&c), Members: members}, nil, nil); err != nil {
		return Chat{}, err
	}
	return c, nil
}

// joinDefault puts a member in the workspace's default channel, made if
// needed; nothing when they are in it already (back in the workspace,
// their membership was kept).
func (i *Instance) joinDefault(ctx context.Context, o *op, workspace, user types.IDV7) error {
	c, err := i.ensureDefault(ctx, o, workspace)
	if err != nil {
		return err
	}
	added, err := o.q.InsertDefaultChannelMembers(ctx, &repository.InsertDefaultChannelMembersParams{
		Workspace: workspace, UserID: types.NewNullIDV7FromIDV7(&user),
	})
	if err != nil {
		i.logger.Warn("failed to add a member to the default channel", zap.Error(err))
		return db.Error(err)
	}
	if len(added) == 0 {
		return nil
	}
	return o.appendEvent(ctx, workspace, c.ID, EventMemberJoined, memberEventData{Users: added}, nil, nil)
}

// refuseHidingDefault refuses to hide the workspace's default channel.
func (i *Instance) refuseHidingDefault(ctx context.Context, o *op, workspace, chat types.IDV7) error {
	row, err := o.q.SelectChat(ctx, &repository.SelectChatParams{Workspace: workspace, ID: chat})
	if db.IsErrNotFound(err) {
		return nil // The update finds no membership either.
	}
	if err != nil {
		i.logger.Warn("failed to read a chat", zap.Error(err))
		return db.Error(err)
	}
	if row.Chat.IsDefault {
		return ErrDefaultChannel
	}
	return nil
}
