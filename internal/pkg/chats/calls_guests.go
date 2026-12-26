package chats

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNotCallStarter is returned when someone else than who started a
	// call invites people from outside the workspace to it.
	ErrNotCallStarter = errors.New("only who started the call invites guests to it")
	// ErrNotPublicChannel is returned for guests in the call of another
	// chat than a public channel open to messages.
	ErrNotPublicChannel = errors.New("guests join the calls of public channels only")
	// ErrNobodyInCall is returned when a guest joins a call before any
	// member is in it.
	ErrNobodyInCall = errors.New("no member is in the call")
)

// MaxGuestDevices is how many devices a guest may be in a call with.
const MaxGuestDevices = 3

// CallGuest is someone from outside the workspace in a call.
type CallGuest struct {
	ID   types.IDV7
	Name string
}

// HostedCall returns a call of a public channel the actor started, which
// guests may be invited to, without its participants. [ErrNotCallStarter]
// for anyone else, [ErrNotPublicChannel] for another chat. The call may
// have ended.
func (i *Instance) HostedCall(ctx context.Context, workspace, chat, id types.IDV7, actor Actor) (Call, error) {
	if _, err := i.requireReader(ctx, workspace, chat, actor); err != nil {
		return Call{}, err
	}
	call, c, err := i.callWithChat(ctx, workspace, id)
	switch {
	case err != nil:
		return Call{}, err
	case c == nil || c.ID != chat:
		return Call{}, ErrNoSuchCall
	case !isPublicChannel(c):
		return Call{}, ErrNotPublicChannel
	case !call.StartedBy.Valid || call.StartedBy.IDV7 != actor.User:
		return Call{}, ErrNotCallStarter
	}
	return callFromDB(call, nil), nil
}

// GuestCall returns a call for a guest of it, with its participants, read
// on the primary: the call of an event, or of a chat, [ErrNotPublicChannel]
// when that is not, or no longer, a public channel open to messages.
func (i *Instance) GuestCall(ctx context.Context, workspace, id types.IDV7) (Call, error) {
	row, c, err := i.callWithChat(ctx, workspace, id)
	if err != nil {
		return Call{}, err
	}
	if !takesGuests(row, c) {
		return Call{}, ErrNotPublicChannel
	}
	calls, err := i.withParticipants(ctx, i.db.Write().GetRepository(), workspace, []*repository.ChatsCall{row})
	if err != nil {
		return Call{}, err
	}
	return calls[0], nil
}

// JoinCallAsGuest adds a device of a guest to a call with a member in it
// ([ErrNobodyInCall] otherwise), within its size, where guests count.
// Whether they are invited is checked by the guests.
func (i *Instance) JoinCallAsGuest(
	ctx context.Context,
	workspace, id types.IDV7,
	guest CallGuest,
	device string,
) (CallAccess, error) {
	if err := checkDevice(device); err != nil {
		return CallAccess{}, err
	}
	if err := i.checkCallQuota(ctx, workspace); err != nil {
		return CallAccess{}, err
	}
	o, c, row, err := i.beginOnGuestCall(ctx, workspace, id, nil)
	if err != nil {
		return CallAccess{}, err
	}
	defer o.rollback(ctx)

	switch {
	case row.EndedAt.Valid:
		return CallAccess{}, ErrCallEnded
	case !takesGuests(row, c):
		return CallAccess{}, ErrNotPublicChannel
	}
	members, err := o.q.CountChatCallParticipants(ctx, &repository.CountChatCallParticipantsParams{
		Workspace: workspace, ID: id,
	})
	if err != nil {
		i.logger.Warn("failed to count call participants", zap.Error(err))
		return CallAccess{}, db.Error(err)
	}
	if members == 0 {
		return CallAccess{}, ErrNobodyInCall
	}
	if err = i.checkCallSize(ctx, o, row, guest.ID); err != nil {
		return CallAccess{}, err
	}
	if err = i.checkGuestDevices(ctx, o, row, guest.ID, device); err != nil {
		return CallAccess{}, err
	}
	// Read while the call is locked, as when they leave it: what came first
	// tells whether their token still works.
	now := time.Now()
	if err = i.placeCall(ctx, o, row); err != nil {
		return CallAccess{}, err
	}
	joined, err := o.q.JoinChatCallAsGuest(ctx, &repository.JoinChatCallAsGuestParams{
		Workspace: workspace, ID: id, Guest: guest.ID, Name: guest.Name, Device: device,
	})
	if err != nil {
		i.logger.Warn("failed to let a guest in a call", zap.Error(err))
		return CallAccess{}, db.Error(err)
	}
	calls, err := i.withParticipants(ctx, o.q, workspace, []*repository.ChatsCall{row})
	if err != nil {
		return CallAccess{}, err
	}
	if joined > 0 {
		if err = i.tellCall(ctx, o, calls[0], EventCallUpdated); err != nil {
			return CallAccess{}, err
		}
		if err = i.tellHeard(ctx, o, calls[0], callPerson{guest.ID, true}, true); err != nil {
			return CallAccess{}, err
		}
	}
	if err = o.commit(ctx); err != nil {
		return CallAccess{}, err
	}
	return i.callAccess(ctx, calls[0], row.Node, roomDevice{user: guest.ID, device: device, guestSince: now})
}

// LeaveCallAsGuest makes a device of a guest leave a call, which goes on.
func (i *Instance) LeaveCallAsGuest(
	ctx context.Context,
	workspace, id, guest types.IDV7,
	device string,
	tx ...pgx.Tx,
) error {
	return i.guestLeaves(ctx, workspace, id, guest, &device, tx)
}

// RemoveCallGuest takes a guest who lost access out of a call, on all
// their devices: the SFU closes their sessions.
func (i *Instance) RemoveCallGuest(ctx context.Context, workspace, id, guest types.IDV7, tx ...pgx.Tx) error {
	return i.guestLeaves(ctx, workspace, id, guest, nil, tx)
}

// guestLeaves makes a device of a guest leave a call, or takes them out of
// it without `device`. Nothing to do once the call ended or is gone.
func (i *Instance) guestLeaves(
	ctx context.Context,
	workspace, id, guest types.IDV7,
	device *string,
	tx []pgx.Tx,
) error {
	o, _, row, err := i.beginOnGuestCall(ctx, workspace, id, tx)
	if errors.Is(err, ErrNoSuchCall) {
		return nil
	}
	if err != nil {
		return err
	}
	defer o.rollback(ctx)
	if row.EndedAt.Valid {
		return nil
	}
	left, err := o.q.LeaveChatCallAsGuest(ctx, &repository.LeaveChatCallAsGuestParams{
		Workspace: workspace, ID: id, Guest: guest, Device: db.FromStringPTR(device),
	})
	if err != nil {
		i.logger.Warn("failed to make a guest leave a call", zap.Error(err))
		return db.Error(err)
	}
	if left > 0 {
		if err = i.announceLeft(ctx, o, row, callPerson{guest, true}); err != nil {
			return err
		}
	}
	// The SFU closes what they left, and the token they were given opens it
	// no more: who is not in the list of the call does not follow it.
	var told messages.Message
	switch {
	case device == nil:
		told = messages.NewCallGuestRemoved(workspace, id, guest)
	case left > 0:
		told = messages.NewCallGuestLeft(workspace, id, guest, *device, time.Now())
	}
	if told != nil {
		if err = i.publishCall(ctx, o, broker.ChannelChat, told, workspace); err != nil {
			return err
		}
	}
	return o.commit(ctx)
}

// checkGuestDevices refuses one more device of a guest in a call past
// [MaxGuestDevices].
func (i *Instance) checkGuestDevices(
	ctx context.Context,
	o *op,
	row *repository.ChatsCall,
	guest types.IDV7,
	device string,
) error {
	parts, err := o.q.SelectChatCallsParticipants(ctx, &repository.SelectChatCallsParticipantsParams{
		Workspace: row.Workspace, Calls: []types.IDV7{row.ID},
	})
	if err != nil {
		i.logger.Warn("failed to list call participants", zap.Error(err))
		return db.Error(err)
	}
	others := 0
	for _, p := range parts {
		if p.External && p.User == guest && p.Device != device && !p.LeftAt.Valid {
			others++
		}
	}
	if others >= MaxGuestDevices {
		return ErrCallFull
	}
	return nil
}

// beginOnGuestCall starts a change of a call by a guest, its chat, if any,
// and the call locked, in the order members' changes lock them. The caller
// rolls the returned operation back.
func (i *Instance) beginOnGuestCall(
	ctx context.Context,
	workspace, id types.IDV7,
	tx []pgx.Tx,
) (*op, *Chat, *repository.ChatsCall, error) {
	o, err := i.begin(ctx, tx)
	if err != nil {
		return nil, nil, nil, err
	}
	row, err := o.q.SelectChatCall(ctx, &repository.SelectChatCallParams{Workspace: workspace, ID: id})
	if err != nil {
		o.rollback(ctx)
		if db.IsErrNotFound(err) {
			return nil, nil, nil, ErrNoSuchCall
		}
		i.logger.Warn("failed to read a call", zap.Error(err))
		return nil, nil, nil, db.Error(err)
	}
	var c *Chat
	if row.Chat.Valid {
		c, err = i.lockByID(ctx, o, workspace, row.Chat.IDV7)
	}
	if err == nil {
		row, err = i.lockCallByID(ctx, o, workspace, id)
	}
	if err != nil {
		o.rollback(ctx)
		return nil, nil, nil, err
	}
	return o, c, row, nil
}

// callWithChat reads a call and its chat, nil for the call of an event, on
// the primary.
func (i *Instance) callWithChat(ctx context.Context, workspace, id types.IDV7) (*repository.ChatsCall, *Chat, error) {
	q := i.db.Write().GetRepository()
	row, err := q.SelectChatCall(ctx,
		&repository.SelectChatCallParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return nil, nil, ErrNoSuchCall
	}
	if err != nil {
		i.logger.Warn("failed to read a call", zap.Error(err))
		return nil, nil, db.Error(err)
	}
	if !row.Chat.Valid {
		return row, nil, nil
	}
	c, err := q.SelectChat(ctx, &repository.SelectChatParams{Workspace: workspace, ID: row.Chat.IDV7})
	if db.IsErrNotFound(err) {
		return nil, nil, ErrNoSuchCall
	}
	if err != nil {
		i.logger.Warn("failed to read the chat of a call", zap.Error(err))
		return nil, nil, db.Error(err)
	}
	return row, new(chatFromDB(&c.Chat)), nil
}

// takesGuests tells whether guests may be in a call: that of an event, or
// of a public channel open to messages.
func takesGuests(row *repository.ChatsCall, c *Chat) bool {
	if c == nil {
		return row.Event.Valid
	}
	return isPublicChannel(c) && writable(c)
}
