package guests

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// NoEnd is when an invitation to the calls of an endless series expires.
var NoEnd = time.Date(9999, time.December, 31, 0, 0, 0, 0, time.UTC)

// CallNotOpenError is returned when joining the call of an event before its
// guests may.
type CallNotOpenError struct {
	// OpensAt is when they may; nil when it is too far to tell.
	OpensAt *time.Time
}

// Error implements error.
func (e *CallNotOpenError) Error() string {
	if e.OpensAt == nil {
		return "event's call is not open yet"
	}
	return "event's call opens at " + e.OpensAt.Format(time.RFC3339)
}

// EventCall is where the calls of an event stand for its guests.
type EventCall struct {
	// Open tells guests may join one now, or wait for a member to start
	// it.
	Open bool
	// OpensAt is when the next one takes them, when none does now; nil when
	// it is too far to tell.
	OpensAt *time.Time
	// Call is the one going on they join; nil without one.
	Call *chats.Call
	// Ongoing are the calls going on that take them: one for each
	// occurrence of a series.
	Ongoing []types.IDV7
	// Occurrence is the original start of the occurrence they join or wait
	// in, while one is [EventCall.Open].
	Occurrence time.Time
}

// WaitingGuest is a guest waiting in the call of an event, nobody from the
// workspace being in it.
type WaitingGuest struct {
	Workspace types.IDV7
	Event     types.IDV7
	// Occurrence is the original start of the occurrence they wait in.
	Occurrence time.Time
	Guest      types.IDV7
	Email      string
}

// EventCalls tells where the calls of events stand: the calendars do.
type EventCalls interface {
	// GuestEventCall is where the calls of an event stand for its guests:
	// [ErrCallEnded] when none will take them any more, and
	// [ErrLinkUnavailable] while the workspace has no calendars.
	GuestEventCall(ctx context.Context, workspace, event types.IDV7) (EventCall, error)
	// GuestWaiting tells the organizer of an event that a guest waits in
	// its call. Called again each time the guest reads the call while they
	// wait.
	GuestWaiting(ctx context.Context, g WaitingGuest) error
}

// EventGuests are the people from outside the workspace who may join the
// calls of an event.
type EventGuests struct {
	Workspace types.IDV7
	Event     types.IDV7
	// InvitedBy is the organizer; nil once their account is gone.
	InvitedBy *types.IDV7
	// Emails are their addresses, at most [MaxCallGuests].
	Emails []string
	// ExpiresAt is when the last of the calls takes nobody any more.
	ExpiresAt time.Time
}

// SetEventCalls sets who tells where the calls of events stand. Called
// once, while the app starts.
func (i *Instance) SetEventCalls(c EventCalls) {
	i.eventCalls = c
}

// SetEventGuests makes `g` who may join the calls of an event, in the
// transaction `tx` of its change: the others lose access at once, and those
// who had it keep their link. With `invite`, the new ones get one, whose
// secret token is returned by address for their mail: none while guest
// access is off.
func (i *Instance) SetEventGuests(
	ctx context.Context,
	tx pgx.Tx,
	g EventGuests,
	invite bool,
) (map[string]string, error) {
	q := i.db.Write().GetRepository().WithTx(tx)
	rows, err := q.SelectEventGuestInvitations(ctx, &repository.SelectEventGuestInvitationsParams{
		Workspace: g.Workspace, Event: g.Event,
	})
	if err != nil {
		return nil, i.dbErr("list the guests of an event", err)
	}
	if len(rows) == 0 && (len(g.Emails) == 0 || !invite) {
		return nil, nil
	}
	allowed, err := i.eventGuestsAllowed(ctx, tx, g)
	if err != nil {
		return nil, err
	}
	var lost []types.IDV7
	for _, r := range rows {
		if n := slices.Index(allowed, r.Email); n >= 0 {
			allowed = slices.Delete(allowed, n, n+1)
			continue
		}
		lost = append(lost, r.ID)
	}
	if len(lost) > 0 {
		revoked, rerr := i.revokeRows(ctx, tx, &repository.RevokeGuestInvitationsParams{
			Workspace: g.Workspace, Ids: lost,
		})
		if rerr != nil {
			return nil, rerr
		}
		InvitationsRevokedTotal.Add(float64(revoked), "member")
	}
	if len(rows) > len(lost) {
		if err = q.ExpireEventGuestInvitations(ctx, &repository.ExpireEventGuestInvitationsParams{
			Workspace: g.Workspace, Event: g.Event, ExpiresAt: g.ExpiresAt,
		}); err != nil {
			return nil, i.dbErr("follow the end of an event", err)
		}
	}
	if !invite || len(allowed) == 0 || !g.ExpiresAt.After(time.Now()) {
		return nil, nil
	}
	return i.inviteEventGuests(ctx, q, g, allowed)
}

// LinkEventGuests gives one more link to the calls of an event, in the
// transaction `tx`, to those of `emails` who may join them now: the token of
// each, by address. Their former links, of which the tokens are not kept, go
// on working.
func (i *Instance) LinkEventGuests(
	ctx context.Context,
	tx pgx.Tx,
	workspace, event types.IDV7,
	emails []string,
) (map[string]string, error) {
	q := i.db.Write().GetRepository().WithTx(tx)
	rows, err := q.SelectEventGuestInvitations(ctx, &repository.SelectEventGuestInvitationsParams{
		Workspace: workspace, Event: event,
	})
	if err != nil {
		return nil, i.dbErr("list the guests of an event", err)
	}
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		if !slices.Contains(emails, r.Email) || !r.ExpiresAt.After(time.Now()) {
			continue
		}
		token, hash := newToken()
		if err = q.InsertGuestInvitationLink(ctx, &repository.InsertGuestInvitationLinkParams{
			TokenHash: hash, Workspace: workspace, Invitation: r.ID,
		}); err != nil {
			return nil, i.dbErr("give a guest another link", err)
		}
		out[r.Email] = token
	}
	return out, nil
}

// eventGuestsAllowed are the addresses that may join the calls of an event:
// none once its organizer left the workspace.
func (i *Instance) eventGuestsAllowed(ctx context.Context, tx pgx.Tx, g EventGuests) ([]string, error) {
	if len(g.Emails) == 0 || g.InvitedBy == nil {
		return nil, nil
	}
	member, err := i.workspaces.IsMember(ctx, g.Workspace, *g.InvitedBy, tx)
	if err != nil {
		return nil, fmt.Errorf("failed to check the organizer is a member: %w", err)
	}
	if !member {
		return nil, nil
	}
	return slices.Clone(g.Emails), nil
}

// inviteEventGuests gives addresses a link to the calls of an event, and
// returns its token by address: none while guest access or mailing is off.
func (i *Instance) inviteEventGuests(
	ctx context.Context,
	q repository.TXQuerier,
	g EventGuests,
	addresses []string,
) (map[string]string, error) {
	if !i.mailing.Enabled(ctx) {
		return nil, nil
	}
	if err := i.Availability(ctx, g.Workspace); errors.Is(err, ErrUnavailable) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	out := make(map[string]string, len(addresses))
	for _, email := range addresses {
		if err := q.UpsertGuest(ctx, &repository.UpsertGuestParams{Workspace: g.Workspace, Email: email}); err != nil {
			return nil, i.dbErr("know who is invited", err)
		}
		token, hash := newToken()
		if err := q.UpsertGuestEventInvitation(ctx, &repository.UpsertGuestEventInvitationParams{
			Workspace: g.Workspace, Email: email, Event: g.Event, TokenHash: hash, InvitedBy: *g.InvitedBy,
			ExpiresAt: g.ExpiresAt,
		}); err != nil {
			return nil, i.dbErr("invite someone to the call of an event", err)
		}
		out[email] = token
	}
	return out, nil
}

// eventCall is where the calls of an event stand, for who holds an
// invitation to them.
func (i *Instance) eventCall(ctx context.Context, v Invitation) (EventCall, error) {
	if i.eventCalls == nil {
		return EventCall{}, ErrLinkUnavailable
	}
	return i.eventCalls.GuestEventCall(ctx, v.Workspace, *v.Event)
}

// callToJoin is the call of a link going on that takes guests now:
// *CallNotOpenError before the call of an event does, and
// [chats.ErrNobodyInCall] when nobody started it.
func (i *Instance) callToJoin(ctx context.Context, v Invitation) (types.IDV7, error) {
	if v.Event == nil {
		return *v.Call, nil
	}
	c, err := i.eventCall(ctx, v)
	switch {
	case err != nil:
		return types.IDV7{}, err
	case !c.Open:
		return types.IDV7{}, &CallNotOpenError{OpensAt: c.OpensAt}
	case c.Call == nil:
		return types.IDV7{}, chats.ErrNobodyInCall
	}
	return c.Call.ID, nil
}
