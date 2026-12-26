package guests

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/users"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// MaxCallGuests is the most people from outside the workspace in a call.
const MaxCallGuests = 5

const (
	// callsCheckJob names the lock of the check of guests in calls.
	callsCheckJob = "guests.calls"
	// callsCheckInterval is how often guests in calls are checked.
	callsCheckInterval = 30 * time.Second
)

var (
	// ErrTooManyCallGuests is returned when inviting more than
	// [MaxCallGuests] people to a call.
	ErrTooManyCallGuests = errors.New("too many guests in the call")
	// ErrCannotJoinCall is returned while the workspace takes no call: it
	// is read-only.
	ErrCannotJoinCall = errors.New("guests cannot join calls now")
)

// CallState is where a call stands for a guest.
type CallState string

// The states.
const (
	// CallWaiting: no member is in it yet.
	CallWaiting CallState = "waiting"
	// CallOpen: they may join.
	CallOpen CallState = "open"
	// CallEarly: the call of an event does not take them yet.
	CallEarly CallState = "early"
)

// Call is a call, as a guest sees it.
type Call struct {
	State CallState
	// OpensAt is when the call of an event takes them, while it is
	// [CallEarly]; nil when it is too far to tell.
	OpensAt *time.Time
	// Call has who is in it now, all of them named; nil for the call of an
	// event nobody started yet.
	Call *chats.Call
}

// InviteToCall invites people from outside the workspace, by email, to a
// call of a public channel the actor started and that goes on, and mails
// each their link: it works for as long as the call. Inviting someone again
// gives them a new link. At most [MaxCallGuests] people at once
// ([ErrTooManyCallGuests]).
func (i *Instance) InviteToCall(
	ctx context.Context,
	workspace, chat, call types.IDV7,
	actor chats.Actor,
	emails []string,
) ([]Invitation, error) {
	c, err := i.chats.HostedCall(ctx, workspace, chat, call, actor)
	if err != nil {
		return nil, err
	}
	if c.EndedAt != nil {
		return nil, chats.ErrCallEnded
	}
	if err = i.Availability(ctx, workspace); err != nil {
		return nil, err
	}
	addresses, err := i.checkAddresses(ctx, workspace, emails)
	if err != nil {
		return nil, err
	}
	w, err := i.workspaces.Get(ctx, workspace)
	if err != nil {
		return nil, fmt.Errorf("failed to load the workspace: %w", err)
	}
	inviter, l, _ := i.inviter(ctx, w, actor.User)
	expires := c.StartedAt.Add(chats.CallMaxDuration)
	return i.send(ctx, workspace, actor.User, addresses, func(q *repository.Queries) error {
		return i.checkCallGuests(ctx, q, workspace, call, addresses)
	}, func(
		q *repository.Queries, email, token string, hash []byte,
	) (*repository.GuestsInvitation, *mailing.Message, error) {
		row, rerr := q.UpsertGuestCallInvitation(ctx, &repository.UpsertGuestCallInvitationParams{
			Workspace: workspace, Email: email, CallID: call, TokenHash: hash, InvitedBy: actor.User,
			ExpiresAt: expires,
		})
		if rerr != nil {
			return nil, nil, i.dbErr("invite someone to a call", rerr)
		}
		return row, mails.GuestCallInvitation(l, w, mails.GuestCall{
			Email: email, Token: token, Inviter: inviter, ExpiresAt: expires,
		}), nil
	})
}

// CallInvitations lists who is invited to a call of a public channel the
// actor started, the last first.
func (i *Instance) CallInvitations(
	ctx context.Context,
	workspace, chat, call types.IDV7,
	actor chats.Actor,
) ([]Invitation, error) {
	c, err := i.chats.HostedCall(ctx, workspace, chat, call, actor)
	if err != nil {
		return nil, err
	}
	rows, err := i.db.Write().GetRepository().SelectCallGuestInvitations(ctx,
		&repository.SelectCallGuestInvitationsParams{Workspace: workspace, CallID: call})
	if err != nil {
		return nil, i.dbErr("list the people invited to a call", err)
	}
	out := make([]Invitation, 0, len(rows))
	for _, r := range rows {
		v := invitationFromDB(r)
		endWithCall(&v, db.FromTimePTR(c.EndedAt))
		out = append(out, v)
	}
	return out, i.settle(ctx, out)
}

// RevokeCallInvitation revokes an invitation to a call of a public channel
// the actor started: who holds it leaves the call at once. Revoking it
// again changes nothing.
func (i *Instance) RevokeCallInvitation(
	ctx context.Context,
	workspace, chat, call types.IDV7,
	actor chats.Actor,
	id types.IDV7,
) error {
	if _, err := i.chats.HostedCall(ctx, workspace, chat, call, actor); err != nil {
		return err
	}
	return i.revoke(ctx, workspace, nil, &call, id)
}

// Call reads the call of a link, for the guest it is for: whether they may
// join it, and who is in it. While a guest who gave their name waits in the
// call of an event, its organizer is told ([EventCalls.GuestWaiting]).
func (i *Instance) Call(ctx context.Context, token, session string) (Call, error) {
	link, s, err := i.authenticate(ctx, KindCall, token, session)
	if err != nil {
		return Call{}, err
	}
	c, out, occurrence, err := i.readCall(ctx, link)
	if err != nil {
		return Call{}, callErr(err)
	}
	if c != nil {
		if c.EndedAt != nil {
			return Call{}, ErrCallEnded
		}
		out.Call = new(i.forGuest(ctx, link.Workspace, *c))
		if slices.ContainsFunc(out.Call.Participants, func(p chats.CallParticipant) bool { return !p.External }) {
			out.State = CallOpen
		}
	}
	if out.State == CallWaiting {
		i.tellWaiting(ctx, link, s, occurrence)
	}
	return out, nil
}

// JoinCall lets a device of a guest in the call of a link, once a member is
// in it ([chats.ErrNobodyInCall]) and within its size
// ([chats.ErrCallFull]). They must have given their name
// ([ErrInvalidName]). The access lasts [chats.GuestCallAccessTTL]: joining
// again gives the next one, if they still may.
func (i *Instance) JoinCall(ctx context.Context, token, session, device string) (chats.CallAccess, error) {
	link, s, err := i.authenticate(ctx, KindCall, token, session)
	if err != nil {
		return chats.CallAccess{}, err
	}
	if link.Workspace.State() != repository.WorkspaceStateActive {
		return chats.CallAccess{}, ErrCannotJoinCall
	}
	if s.Name == "" {
		return chats.CallAccess{}, ErrInvalidName
	}
	call, err := i.callToJoin(ctx, link.Invitation)
	if err != nil {
		return chats.CallAccess{}, err
	}
	access, err := i.chats.JoinCallAsGuest(ctx, link.Workspace.ID(), call,
		chats.CallGuest{ID: link.Guest, Name: s.Name}, device)
	if err != nil {
		return chats.CallAccess{}, callErr(err)
	}
	access.Call = i.forGuest(ctx, link.Workspace, access.Call)
	return access, nil
}

// LeaveCall makes a device of a guest leave the call of a link.
func (i *Instance) LeaveCall(ctx context.Context, token, session, device string) error {
	link, _, err := i.authenticate(ctx, KindCall, token, session)
	if errors.Is(err, ErrCallEnded) {
		return nil
	}
	if err != nil {
		return err
	}
	if link.Invitation.Event == nil {
		return i.chats.LeaveCallAsGuest(ctx, link.Workspace.ID(), *link.Invitation.Call, link.Guest, device)
	}
	c, err := i.eventCall(ctx, link.Invitation)
	if errors.Is(err, ErrCallEnded) {
		return nil
	}
	if err != nil {
		return err
	}
	// The call they left may not be the one their link now opens.
	for _, id := range c.Ongoing {
		if err = i.chats.LeaveCallAsGuest(ctx, link.Workspace.ID(), id, link.Guest, device); err != nil {
			return err
		}
	}
	return nil
}

// CheckCallsOnce takes out of the calls the guests whose invitation does
// not work any more: a switch of guest access turned off, who invited them
// gone, the workspace locked or read-only, the channel not public any
// more, or the call of an event closed to them. Those who left are checked
// as long as a token of theirs may open the call. Errors are logged, and
// the next pass tries again.
func (i *Instance) CheckCallsOnce() {
	ctx, cancel := context.WithTimeout(i.runningCtx, callsCheckInterval)
	defer cancel()
	if _, err := db.RunExclusive(ctx, i.db, callsCheckJob, func(ctx context.Context, _ pgx.Tx) error {
		rows, err := i.db.Write().GetRepository().SelectGuestsInCalls(ctx,
			time.Now().Add(-chats.GuestCallAccessTTL))
		if err != nil {
			return err
		}
		for _, r := range rows {
			v := invitationFromDB(&r.GuestsInvitation)
			if err = i.stillInCall(ctx, v, r.CallID, r.Guest); err == nil {
				continue
			}
			if !lostCall(err) {
				i.logger.Warn("failed to check a guest in a call", zap.Error(err), zap.Stringer("call", r.CallID))
				continue
			}
			if err = i.chats.RemoveCallGuest(ctx, v.Workspace, r.CallID, r.Guest); err != nil {
				i.logger.Warn("failed to take a guest out of a call", zap.Error(err), zap.Stringer("call", r.CallID))
			}
		}
		return nil
	}); err != nil {
		i.logger.Error("failed to check the guests in calls", zap.Error(err))
	}
}

// checkCallGuests refuses addresses that would make more than
// [MaxCallGuests] guests invited to a call.
func (i *Instance) checkCallGuests(
	ctx context.Context,
	q *repository.Queries,
	workspace, call types.IDV7,
	addresses []string,
) error {
	rows, err := q.SelectCallGuestInvitations(ctx,
		&repository.SelectCallGuestInvitationsParams{Workspace: workspace, CallID: call})
	if err != nil {
		return i.dbErr("count the people invited to a call", err)
	}
	people := len(addresses)
	for _, r := range rows {
		if !r.RevokedAt.Valid && !slices.Contains(addresses, r.Email) {
			people++
		}
	}
	if people > MaxCallGuests {
		return ErrTooManyCallGuests
	}
	return nil
}

// stillInCall checks a guest in a call may stay in it.
func (i *Instance) stillInCall(ctx context.Context, v Invitation, call, guest types.IDV7) error {
	link, err := i.check(ctx, v, guest)
	if err != nil {
		return err
	}
	if link.Workspace.State() != repository.WorkspaceStateActive {
		return ErrCannotJoinCall
	}
	if v.Event == nil {
		_, err = i.chats.GuestCall(ctx, v.Workspace, call)
		return callErr(err)
	}
	c, err := i.eventCall(ctx, v)
	if err == nil && !slices.Contains(c.Ongoing, call) {
		err = ErrCallEnded
	}
	return err
}

// readCall reads the call of a link, nil when the call of an event is not
// going on, with where it stands until someone from the workspace is in it,
// and the occurrence of an event it is of.
func (i *Instance) readCall(ctx context.Context, link Link) (*chats.Call, Call, time.Time, error) {
	if link.Invitation.Event == nil {
		c, err := i.chats.GuestCall(ctx, link.Workspace.ID(), *link.Invitation.Call)
		return &c, Call{State: CallWaiting}, time.Time{}, err
	}
	c, err := i.eventCall(ctx, link.Invitation)
	switch {
	case err != nil:
		return nil, Call{}, time.Time{}, err
	case !c.Open:
		return nil, Call{State: CallEarly, OpensAt: c.OpensAt}, time.Time{}, nil
	}
	return c.Call, Call{State: CallWaiting}, c.Occurrence, nil
}

// tellWaiting tells the organizer of an event that a guest waits in its
// call, once they gave their name and while the workspace takes calls.
// Failures are logged: the guest reads where the call stands all the same.
func (i *Instance) tellWaiting(ctx context.Context, link Link, s Session, occurrence time.Time) {
	if link.Invitation.Event == nil || s.Name == "" || link.Workspace.State() != repository.WorkspaceStateActive {
		return
	}
	if err := i.eventCalls.GuestWaiting(ctx, WaitingGuest{
		Workspace: link.Workspace.ID(), Event: *link.Invitation.Event, Occurrence: occurrence,
		Guest: link.Guest, Email: link.Invitation.Email,
	}); err != nil {
		i.logger.Warn("failed to tell the organizer a guest waits", zap.Error(err))
	}
}

// forGuest keeps of a call what a guest is shown: who is in it now, named,
// its bots, and nothing of the channel.
func (i *Instance) forGuest(ctx context.Context, w workspaces.Workspace, c chats.Call) chats.Call {
	out := chats.Call{
		Workspace: c.Workspace, ID: c.ID, Kind: c.Kind, StartedAt: c.StartedAt, EndedAt: c.EndedAt, Bots: c.Bots,
	}
	out.Participants = make([]chats.CallParticipant, 0, len(c.Participants))
	nicknames, names := i.nicknames(ctx, w.ID()), map[types.IDV7]string{}
	for _, p := range c.Participants {
		if p.LeftAt != nil {
			continue
		}
		if !p.External {
			name, known := names[p.User]
			if !known {
				name = i.memberName(ctx, w, p.User, nicknames)
				names[p.User] = name
			}
			p.Name = name
		}
		out.Participants = append(out.Participants, p)
	}
	return out
}

// memberName is a member's name, empty when it cannot be read.
func (i *Instance) memberName(ctx context.Context, w workspaces.Workspace, user types.IDV7, nicknames bool) string {
	var u users.User
	u, err := i.users.Get(ctx, user)
	if err != nil {
		i.logger.Warn("failed to load a member in a call", zap.Error(err))
		return ""
	}
	return i.nameOf(ctx, w, u, nicknames)
}

// startCallsCheck checks the guests in calls on a ticker until runningCtx
// is cancelled.
func (i *Instance) startCallsCheck() {
	go func() {
		t := time.NewTicker(callsCheckInterval)
		defer t.Stop()
		for {
			select {
			case <-t.C:
				i.CheckCallsOnce()
			case <-i.runningCtx.Done():
				return
			}
		}
	}()
}

// callErr reads the errors of a call for its guests.
func callErr(err error) error {
	switch {
	case errors.Is(err, chats.ErrCallEnded), errors.Is(err, chats.ErrNoSuchCall):
		return ErrCallEnded
	case errors.Is(err, chats.ErrNotPublicChannel), errors.Is(err, chats.ErrNoSuchChat):
		return ErrLinkUnavailable
	}
	return err
}

// lostCall tells whether an error means a guest may not be in a call, and
// not that it could not be checked.
func lostCall(err error) bool {
	for _, cause := range []error{
		ErrInvitationRevoked, ErrCallEnded, ErrLinkUnavailable, ErrNoSuchLink, ErrUnavailable, ErrCannotJoinCall,
	} {
		if errors.Is(err, cause) {
			return true
		}
	}
	return false
}
