package calendars

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"busypeople.tech/server/internal/pkg/chats"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/pkg/types"
)

// callSearchYears is how far the next call of a series is looked for.
const callSearchYears = 5

// CallJoiners are the people invited by email who may join the call of the
// event, guest access permitting: those the organizer chose, or, while they
// chose for nobody, all of them if they are [guests.MaxCallGuests] at most.
// None without a call.
func (e *Event) CallJoiners() map[types.IDV7]bool {
	out := map[types.IDV7]bool{}
	if !e.CallEnabled || e.Status == repository.CalendarEventStatusCancelled {
		return out
	}
	chosen := slices.ContainsFunc(e.External, func(a ExternalAttendee) bool { return a.CanJoinCall != nil })
	everyone := !chosen && len(e.External) <= guests.MaxCallGuests
	for _, a := range e.External {
		if everyone || a.CanJoinCall != nil && *a.CanJoinCall {
			out[a.ID] = true
		}
	}
	return out
}

// GuestEventCall is where the calls of an event stand for the people
// invited to them by email, from the start of each occurrence to
// [CallOpenAfter] its end. They join the one going on, the last started if
// several are, or else wait in the last occurrence started.
func (i *Instance) GuestEventCall(ctx context.Context, workspace, event types.IDV7) (guests.EventCall, error) {
	if err := i.requireEnabled(ctx, workspace); errors.Is(err, ErrDisabled) {
		return guests.EventCall{}, guests.ErrLinkUnavailable
	} else if err != nil {
		return guests.EventCall{}, err
	}
	events, err := i.withOverrides(ctx, i.db.Write().GetRepository(), workspace, event)
	if errors.Is(err, ErrNoSuchEvent) {
		return guests.EventCall{}, guests.ErrCallEnded
	}
	if err != nil {
		return guests.EventCall{}, err
	}
	if e := events[0]; !e.CallEnabled || e.Status == repository.CalendarEventStatusCancelled {
		return guests.EventCall{}, guests.ErrCallEnded
	}
	now := time.Now()
	started, err := Occurrences(events, now.Add(-CallOpenAfter), now, MaxOccurrences)
	if err != nil {
		return guests.EventCall{}, err
	}
	started = slices.DeleteFunc(started, func(o Occurrence) bool { return !hasCall(o) })
	if len(started) == 0 {
		return nextCall(events, now)
	}
	calls, err := i.chats.EventCalls(ctx, workspace, event)
	if err != nil {
		return guests.EventCall{}, err
	}
	out := guests.EventCall{Open: true, Occurrence: originalStart(started[len(started)-1])}
	for _, o := range started {
		n := slices.IndexFunc(calls, func(c chats.Call) bool { return sameOccurrence(c.Occurrence, o.RecurrenceID) })
		if n >= 0 {
			out.Call = &calls[n]
			out.Ongoing = append(out.Ongoing, calls[n].ID)
			out.Occurrence = originalStart(o)
		}
	}
	return out, nil
}

// syncCallGuests makes the people who may join the calls of an event, as it
// is now in the transaction, those [Event.CallJoiners] tells, at once. With
// `invite`, returns the secret token of the link of the new ones, by
// address, to mail them. Nobody may once the event is deleted.
func (i *Instance) syncCallGuests(
	ctx context.Context,
	o *op,
	workspace, event types.IDV7,
	invite bool,
) (map[string]string, error) {
	g := guests.EventGuests{Workspace: workspace, Event: event}
	events, err := i.withOverrides(ctx, o.q, workspace, event)
	if err != nil && !errors.Is(err, ErrNoSuchEvent) {
		return nil, err
	}
	if err == nil {
		e := events[0]
		external, xerr := i.external(ctx, o.q, workspace, []types.IDV7{event})
		if xerr != nil {
			return nil, xerr
		}
		e.External = external[event]
		joins := e.CallJoiners()
		for _, a := range e.External {
			if joins[a.ID] {
				g.Emails = append(g.Emails, a.Email)
			}
		}
		g.InvitedBy, g.ExpiresAt = e.CreatedBy, lastCallEnd(events)
	}
	tokens, err := i.guests.SetEventGuests(ctx, o.tx, g, invite)
	if err != nil {
		return nil, fmt.Errorf("failed to set who joins the call of an event: %w", err)
	}
	return tokens, nil
}

// updateCallGuests follows a change of an event, and of who is invited to
// it by email, with the people who may join its calls. Returns the tokens
// of the new ones, as [Instance.syncCallGuests].
func (i *Instance) updateCallGuests(
	ctx context.Context,
	o *op,
	t target,
	changed Event,
) (map[string]string, error) {
	before := t.event
	if !before.CallEnabled && !changed.CallEnabled {
		return nil, nil
	}
	if t.scope == ScopeOne || changed.ID == before.ID {
		return i.syncCallGuests(ctx, o, before.Workspace, before.ID, true)
	}
	if _, err := i.syncCallGuests(ctx, o, before.Workspace, before.ID, false); err != nil {
		return nil, err
	}
	return i.syncCallGuests(ctx, o, changed.Workspace, changed.ID, true)
}

// mailCallGuests mails their link to people who may join the call of an
// event from now on, when no other mail about the event gives it to them,
// with the calendar file of `series`, the event or the series of `e`.
func (i *Instance) mailCallGuests(
	ctx context.Context,
	o *op,
	e Event,
	series types.IDV7,
	people []ExternalAttendee,
	tokens map[string]string,
) error {
	if len(tokens) == 0 {
		return nil
	}
	people = slices.DeleteFunc(slices.Clone(people), func(a ExternalAttendee) bool { return tokens[a.Email] == "" })
	people, err := i.mailable(ctx, o, e.Workspace, people, mails.CalendarUpdated)
	if err != nil || len(people) == 0 {
		return err
	}
	w, err := i.workspaces.Get(ctx, e.Workspace, o.tx)
	if err != nil {
		return fmt.Errorf("failed to load the workspace: %w", err)
	}
	organizer, l := i.organizerOf(ctx, o.tx, w, &e)
	file, err := i.externalFile(ctx, o, w, l, externalMail{
		about: e, series: []types.IDV7{series}, callTokens: tokens,
	}, people)
	if err != nil {
		return err
	}
	for _, a := range people {
		calendar, fileErr := file.of(a.Email)
		if fileErr != nil {
			return fileErr
		}
		if _, err = i.mailing.NewMail(ctx, mails.GuestEventCallInvitation(l, w, mails.GuestEventCall{
			Email: a.Email, Token: tokens[a.Email], Inviter: organizer, Title: e.Title, When: when(e, nil),
			Repeats: e.Recurrence != "", Calendar: calendar,
		}), o.tx); err != nil {
			return fmt.Errorf("failed to queue the link of a call: %w", err)
		}
	}
	return nil
}

// chooseCallGuests records, on people invited by email, the choices given
// of whether they may join the call of the event.
func (i *Instance) chooseCallGuests(
	ctx context.Context,
	q repository.Querier,
	workspace types.IDV7,
	people []ExternalAttendee,
	list []ExternalInvite,
) error {
	for n, a := range people {
		at := slices.IndexFunc(list, func(in ExternalInvite) bool { return in.Email == a.Email })
		if at < 0 || list[at].CanJoinCall == nil ||
			a.CanJoinCall != nil && *a.CanJoinCall == *list[at].CanJoinCall {
			continue
		}
		people[n].CanJoinCall = list[at].CanJoinCall
		if err := q.SetExternalCanJoinCall(ctx, &repository.SetExternalCanJoinCallParams{
			CanJoinCall: *list[at].CanJoinCall, Workspace: workspace, ID: a.ID,
		}); err != nil {
			return i.dbErr("choose who joins the call of an event", err)
		}
	}
	return nil
}

// withOverrides loads an event, and the occurrences of it changed on their
// own after it: [ErrNoSuchEvent] when it is gone.
func (i *Instance) withOverrides(
	ctx context.Context,
	q repository.Querier,
	workspace, event types.IDV7,
) ([]Event, error) {
	row, err := q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{Workspace: workspace, ID: event})
	if db.IsErrNotFound(err) {
		return nil, ErrNoSuchEvent
	}
	if err != nil {
		return nil, i.dbErr("load an event", err)
	}
	out := []Event{eventFromDB(row)}
	if out[0].Recurrence == "" {
		return out, nil
	}
	rows, err := q.SelectEventOverridesOf(ctx, &repository.SelectEventOverridesOfParams{
		Workspace: workspace, Parents: []types.IDV7{event},
	})
	if err != nil {
		return nil, i.dbErr("list changed occurrences", err)
	}
	for _, r := range rows {
		out = append(out, eventFromDB(r))
	}
	return out, nil
}

// checkCallChoices refuses more than [guests.MaxCallGuests] people chosen to
// join a call: [guests.ErrTooManyCallGuests].
func checkCallChoices(choices []*bool) error {
	chosen := 0
	for _, c := range choices {
		if c != nil && *c {
			chosen++
		}
	}
	if chosen > guests.MaxCallGuests {
		return guests.ErrTooManyCallGuests
	}
	return nil
}

// nextCall tells when the next call of an event takes people invited to it
// by email: [guests.ErrCallEnded] when none will.
func nextCall(events []Event, now time.Time) (guests.EventCall, error) {
	end := lastCallEnd(events)
	for n, from := 0, now; n < callSearchYears && from.Before(end); n, from = n+1, from.Add(MaxRange) {
		list, err := Occurrences(events, from, from.Add(MaxRange), MaxOccurrences)
		if err != nil {
			return guests.EventCall{}, err
		}
		for _, o := range list {
			if o.Start.After(now) && hasCall(o) {
				return guests.EventCall{OpensAt: &o.Start}, nil
			}
		}
	}
	if end.Before(guests.NoEnd) {
		return guests.EventCall{}, guests.ErrCallEnded
	}
	return guests.EventCall{}, nil
}

// lastCallEnd is when the last call of an event, given with its changed
// occurrences, takes nobody any more: [guests.NoEnd] for an endless series.
func lastCallEnd(events []Event) time.Time {
	end := events[0].LastEnd
	if end == nil {
		return guests.NoEnd
	}
	last := *end
	for _, o := range events[1:] {
		if o.End.After(last) {
			last = o.End
		}
	}
	return last.Add(CallOpenAfter)
}

// hasCall tells whether an occurrence has a call.
func hasCall(o Occurrence) bool {
	return o.Details != nil && o.Details.CallEnabled && o.Status != repository.CalendarEventStatusCancelled
}

// originalStart is the original start of an occurrence of a series, which
// names it, or the start of an event.
func originalStart(o Occurrence) time.Time {
	if o.RecurrenceID != nil {
		return *o.RecurrenceID
	}
	return o.Start
}
