package chats

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// handlerPrivate names the handler following identity changes in private
// chats. It runs once per event, on the normal channel, in the broker's
// transaction.
const handlerPrivate = "chats_private"

// OnIdentityChanged follows a change of a user's end-to-end encryption
// identity in their private chats: a security notice in each, and on a new
// identity, the user is pending again, since their old devices are gone;
// where nobody else is active, the chat's MLS group restarts with them as
// its founder. A revoked device loses its welcomes.
func (i *Instance) OnIdentityChanged(
	ctx context.Context,
	user types.IDV7,
	change string,
	version int32,
	device *types.IDV7,
	tx ...pgx.Tx,
) error {
	event := securityEvent(change, version)
	o, err := i.begin(ctx, tx)
	if err != nil {
		return err
	}
	defer o.rollback(ctx)

	if change == messages.E2EEDeviceRevoked && device != nil {
		if err = o.q.DeleteDeviceMLSWelcomes(ctx, *device); err != nil {
			i.logger.Warn("failed to drop device MLS welcomes", zap.Error(err))
			return db.Error(err)
		}
	}
	if event == "" {
		return o.commit(ctx)
	}
	chats, err := o.q.SelectUserPrivateChats(ctx, user)
	if err != nil {
		i.logger.Warn("failed to list private chats", zap.Error(err))
		return db.Error(err)
	}
	for _, r := range chats {
		if err = i.securityNotice(ctx, o, r.Workspace, r.ID, user, event); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

func (i *Instance) registerPrivateHandlers() error {
	return i.broker.RegisterHandler(handlerPrivate, broker.ChannelNormal, messages.TypeE2EEIdentityUpdated,
		i.onE2EEIdentityUpdated)
}

func (i *Instance) unregisterPrivateHandlers() {
	i.broker.UnregisterHandler(handlerPrivate, broker.ChannelNormal, messages.TypeE2EEIdentityUpdated)
}

func (i *Instance) onE2EEIdentityUpdated(ctx context.Context, tx pgx.Tx, env *messages.Envelope) error {
	msg, err := messages.FromEnvelope[*messages.E2EEIdentityUpdated](env)
	if err != nil {
		return err
	}
	var device *types.IDV7
	if msg.Device.Valid {
		device = new(msg.Device.IDV7)
	}
	return i.OnIdentityChanged(ctx, msg.UserID, msg.Change, msg.Version, device, tx)
}

// securityNotice posts a security notice about a user in one of their
// private chats; a new identity makes them pending again, or restarts the
// chat's MLS group with them as its founder when nobody else is active.
func (i *Instance) securityNotice(ctx context.Context, o *op, workspace, chat, user types.IDV7, event string) error {
	c, _, err := i.lock(ctx, o, workspace, chat, Actor{User: user})
	if errors.Is(err, ErrNoSuchChat) {
		return nil
	}
	if err != nil {
		return err
	}
	users := []types.IDV7{user}
	if event == SystemSecurityKeyChanged {
		if err = o.q.MarkChatMemberPending(ctx, &repository.MarkChatMemberPendingParams{
			Workspace: workspace, Chat: chat, UserID: user,
		}); err != nil {
			i.logger.Warn("failed to mark chat member pending", zap.Error(err))
			return db.Error(err)
		}
		if err = o.q.DeleteChatMLSUserWelcomes(ctx, &repository.DeleteChatMLSUserWelcomesParams{
			Workspace: workspace, Chat: chat, UserID: user,
		}); err != nil {
			i.logger.Warn("failed to drop MLS welcomes", zap.Error(err))
			return db.Error(err)
		}
		if err = o.postSystem(ctx, c, SystemData{Event: event, Users: users}); err != nil {
			return err
		}
		if err = i.restartIfOrphaned(ctx, o, c, users, restartIdentityChanged); err != nil {
			return err
		}
		return o.appendEvent(ctx, workspace, chat, EventMemberUpdated, memberEventData{Users: users}, nil, nil)
	}
	return o.postSystem(ctx, c, SystemData{Event: event, Users: users})
}

// securityEvent maps an identity change to its security notice; none for
// a user's first identity, which nobody saw before.
func securityEvent(change string, version int32) string {
	switch change {
	case messages.E2EEIdentityNew:
		if version > 1 {
			return SystemSecurityKeyChanged
		}
	case messages.E2EEDeviceAdded:
		return SystemDeviceAdded
	case messages.E2EEDeviceRevoked:
		return SystemDeviceRemoved
	case messages.E2EEAccountRestored:
		return SystemAccountRestored
	}
	return ""
}
