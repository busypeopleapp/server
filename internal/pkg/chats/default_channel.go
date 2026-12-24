package chats

import (
	"context"
	"fmt"

	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// MaxOpenDefaultMentions is how many members a workspace has at most for
// anyone to use @channel and @here in its default channel; beyond, only
// its admins.
const MaxOpenDefaultMentions = 1000

// EnsureDefaultChannel makes sure a workspace has its default channel,
// "General" in its default language, with every active member in it:
// created (and its members added) the first time, then left as it is.
// Returns it.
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
	name, err := i.defaultChannelName(ctx, workspace)
	if err != nil {
		return Chat{}, err
	}
	row, err := o.q.InsertDefaultChannel(ctx, &repository.InsertDefaultChannelParams{
		Workspace: workspace, Name: name,
	})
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

// defaultChannelName is the name a workspace's default channel is created
// with, in the workspace's default language.
func (i *Instance) defaultChannelName(ctx context.Context, workspace types.IDV7) (string, error) {
	code, err := i.workspaceSettings.String(ctx, workspace, workspacesettings.DefaultLocale)
	if err != nil {
		return "", fmt.Errorf("failed to read the workspace's default language: %w", err)
	}
	loc, err := i18n.Get(repository.Locale(code))
	if err != nil {
		loc = i18n.DefaultLocale
	}
	return loc.GetC("default channel name", "General"), nil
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
