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
	"busypeople.tech/server/pkg/types"
)

// When the call of an event takes people.
const (
	// CallOpensBefore is how long before the start of the event.
	CallOpensBefore = 15 * time.Minute
	// CallOpenAfter is how long after its end.
	CallOpenAfter = 12 * time.Hour
)

var (
	// ErrAllDayCall is returned for an all-day event with a call.
	ErrAllDayCall = errors.New("all-day events have no call")
	// ErrOccurrenceCall is returned when turning the call of one occurrence
	// of a series on or off.
	ErrOccurrenceCall = errors.New("the call is the whole series'")
	// ErrCallsDisabled is returned when giving an event a call in a
	// workspace whose chats are off.
	ErrCallsDisabled = errors.New("calls are off in this workspace")
	// ErrNoEventCall is returned for the call of an event without one, or
	// cancelled.
	ErrNoEventCall = errors.New("event has no call")
	// ErrCallOver is returned once the call of an event takes nobody any
	// more.
	ErrCallOver = errors.New("event's call is over")
)

// CallNotOpenError is returned before the call of an event opens.
type CallNotOpenError struct {
	OpensAt time.Time
}

// Error implements error.
func (e *CallNotOpenError) Error() string {
	return "event's call opens at " + e.OpensAt.Format(time.RFC3339)
}

// CallState is where the call of an event stands.
type CallState string

// The states.
const (
	// CallEarly: it is not open yet.
	CallEarly CallState = "early"
	// CallOpen: nobody started it yet, or it ended and may start again.
	CallOpen CallState = "open"
	// CallOngoing: people are in it.
	CallOngoing CallState = "ongoing"
	// CallOver: it takes nobody any more.
	CallOver CallState = "over"
)

// EventCall is the call of an event, or of an occurrence of a series.
type EventCall struct {
	State    CallState
	OpensAt  time.Time
	ClosesAt time.Time
	// Call is the one going on.
	Call *chats.Call
}

// EventCall reads the call of an event, for its creator and its attendees:
// for a series, that of the occurrence starting (originally) at
// `occurrence`. [ErrNotInvited] for anyone else, [ErrNoEventCall] when the
// event has none.
func (i *Instance) EventCall(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	actor Actor,
) (EventCall, error) {
	c, err := i.callable(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return EventCall{}, err
	}
	calls, err := i.chats.EventCalls(ctx, workspace, c.target.Event)
	if err != nil {
		return EventCall{}, err
	}
	out := c.read(calls, time.Now())
	if out.Call != nil {
		i.chats.SetEventCallRights(ctx, out.Call, actor.User, c.creator)
	}
	return out, nil
}

// StartCall starts the call of an event, or joins the one going on, with a
// device of its creator or of an attendee, from [CallOpensBefore] its start
// ([CallNotOpenError]) to [CallOpenAfter] its end ([ErrCallOver]).
func (i *Instance) StartCall(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	kind repository.ChatCallKind,
	device string,
	actor Actor,
) (chats.CallAccess, error) {
	c, err := i.openCall(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return chats.CallAccess{}, err
	}
	access, err := i.chats.StartEventCall(ctx, c.target, kind, device, actor.User)
	if err != nil {
		return chats.CallAccess{}, err
	}
	return i.withRights(ctx, access, c, actor), nil
}

// JoinCall joins the call going on of an event, when [Instance.StartCall]
// could start it: [chats.ErrNoSuchCall] without one.
func (i *Instance) JoinCall(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	device string,
	actor Actor,
) (chats.CallAccess, error) {
	c, err := i.openCall(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return chats.CallAccess{}, err
	}
	access, err := i.chats.JoinEventCall(ctx, c.target, device, actor.User)
	if err != nil {
		return chats.CallAccess{}, err
	}
	return i.withRights(ctx, access, c, actor), nil
}

// LeaveCall makes a device of the actor leave the call of an event.
func (i *Instance) LeaveCall(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	device string,
	actor Actor,
) error {
	c, err := i.callable(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return err
	}
	return i.chats.LeaveEventCall(ctx, c.target, device, actor.User)
}

// EndCall ends the call of an event for everyone: who started it and the
// creator of the event can.
func (i *Instance) EndCall(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	actor Actor,
) error {
	c, err := i.callable(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return err
	}
	err = i.chats.EndEventCall(ctx, c.target, actor.User, c.creator)
	if errors.Is(err, chats.ErrForbidden) {
		return ErrForbidden
	}
	return err
}

// callable is an event, or an occurrence of a series, with a call.
type callable struct {
	target     chats.EventTarget
	start, end time.Time
	// creator tells the actor created the event.
	creator bool
}

// window is when it takes members.
func (c callable) window() (time.Time, time.Time) {
	return c.start.Add(-CallOpensBefore), c.end.Add(CallOpenAfter)
}

// read is where the call stands at `now`, with the calls going on of its
// event.
func (c callable) read(calls []chats.Call, now time.Time) EventCall {
	opens, closes := c.window()
	out := EventCall{State: CallOpen, OpensAt: opens, ClosesAt: closes}
	switch {
	case now.Before(opens):
		out.State = CallEarly
	case !now.Before(closes):
		out.State = CallOver
	}
	for _, call := range calls {
		if sameOccurrence(call.Occurrence, c.target.Occurrence) {
			out.Call = &call
			if out.State == CallOpen {
				out.State = CallOngoing
			}
		}
	}
	return out
}

// openCall is [Instance.callable] while it takes members.
func (i *Instance) openCall(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	actor Actor,
) (callable, error) {
	c, err := i.callable(ctx, workspace, id, occurrence, actor)
	if err != nil {
		return callable{}, err
	}
	switch s := c.read(nil, time.Now()); s.State {
	case CallEarly:
		return callable{}, &CallNotOpenError{OpensAt: s.OpensAt}
	case CallOver:
		return callable{}, ErrCallOver
	case CallOpen, CallOngoing:
	}
	return c, nil
}

// callable loads an event with a call, or an occurrence of a series, for
// its creator or an attendee.
func (i *Instance) callable(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	actor Actor,
) (callable, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return callable{}, err
	}
	q := i.db.Write().GetRepository()
	row, err := q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{Workspace: workspace, ID: id})
	if err == nil && row.Parent.Valid {
		occurrence = db.ToTimePTR(row.RecurrenceID)
		row, err = q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{
			Workspace: workspace, ID: row.Parent.IDV7,
		})
	}
	if db.IsErrNotFound(err) {
		return callable{}, ErrNoSuchEvent
	}
	if err != nil {
		return callable{}, i.dbErr("load an event", err)
	}
	e := eventFromDB(row)
	creator := e.CreatedBy != nil && *e.CreatedBy == actor.User
	if !creator {
		invited, invErr := q.IsEventAttendee(ctx, &repository.IsEventAttendeeParams{
			Workspace: workspace, Event: e.ID, UserID: actor.User,
		})
		if invErr != nil {
			return callable{}, i.dbErr("check an invitation", invErr)
		}
		if !invited {
			return callable{}, ErrNotInvited
		}
	}
	at, o, err := i.occurrenceAt(ctx, q, e, occurrence)
	if err != nil {
		return callable{}, err
	}
	if !o.CallEnabled || e.Status == repository.CalendarEventStatusCancelled ||
		o.Status == repository.CalendarEventStatusCancelled {
		return callable{}, ErrNoEventCall
	}
	return callable{target: callTarget(e, at), start: o.Start, end: o.End, creator: creator}, nil
}

// occurrenceAt is the occurrence of a series starting (originally) at
// `occurrence`, changed on its own or not, with that start: the event
// itself, with none, when it is not a series.
func (i *Instance) occurrenceAt(
	ctx context.Context,
	q repository.Querier,
	e Event,
	occurrence *time.Time,
) (*time.Time, Event, error) {
	if e.Recurrence == "" {
		if occurrence != nil && !occurrence.Equal(e.Start) {
			return nil, Event{}, ErrInvalidOccurrence
		}
		return nil, e, nil
	}
	if occurrence == nil {
		return nil, Event{}, ErrInvalidOccurrence
	}
	at := occurrence.Truncate(time.Second).UTC()
	row, err := q.SelectCalendarEventOverride(ctx, &repository.SelectCalendarEventOverrideParams{
		Workspace: e.Workspace, Parent: e.ID, RecurrenceID: at,
	})
	if err == nil {
		return &at, eventFromDB(row), nil
	}
	if !db.IsErrNotFound(err) {
		return nil, Event{}, i.dbErr("load a changed occurrence", err)
	}
	rule, err := ParseRecurrence(e.Recurrence, e.Start, e.TimeZone)
	if err != nil {
		return nil, Event{}, err
	}
	if !isOccurrence(rule, at) || slices.ContainsFunc(e.ExDates, at.Equal) {
		return nil, Event{}, ErrInvalidOccurrence
	}
	o := e
	o.Start, o.End = at, at.Add(e.End.Sub(e.Start))
	return &at, o, nil
}

// checkCall checks an event may get a call: the workspace's chats are on,
// which calls are a part of.
func (i *Instance) checkCall(ctx context.Context, workspace types.IDV7, added bool) error {
	if !added {
		return nil
	}
	on, err := i.workspaceSettings.Bool(ctx, workspace, chats.WorkspaceEnabled)
	if err != nil {
		return fmt.Errorf("failed to read whether chats are enabled: %w", err)
	}
	if !on {
		return ErrCallsDisabled
	}
	return nil
}

// updateCalls applies a change of an event to its calls going on: they end
// when it has none any more, or is cancelled, and follow the new series of
// a `following` change. The occurrences changed on their own have a call as
// their series does.
func (i *Instance) updateCalls(ctx context.Context, o *op, t target, changed Event, actor Actor) error {
	before := t.event
	if !before.CallEnabled && !changed.CallEnabled {
		return nil
	}
	target := callTarget(before, t.occurrence)
	if t.scope != ScopeOne {
		if err := i.updateSeriesCalls(ctx, o, target, before, changed); err != nil {
			return err
		}
		target = callTarget(changed, nil)
	}
	if changed.CallEnabled && changed.Status != repository.CalendarEventStatusCancelled {
		return nil
	}
	return i.chats.EndEventCalls(ctx, o.tx, target, false, actor.User)
}

// updateSeriesCalls follows a change of a whole event, or of the occurrences
// from that of `from` on, which `changed` then is the series of.
func (i *Instance) updateSeriesCalls(ctx context.Context, o *op, from chats.EventTarget, before, changed Event) error {
	if changed.ID != before.ID {
		if err := i.chats.MoveEventCalls(ctx, o.tx, from, changed.ID); err != nil {
			return err
		}
	}
	if changed.CallEnabled == before.CallEnabled {
		return nil
	}
	if err := o.q.SetOccurrencesCallEnabled(ctx, &repository.SetOccurrencesCallEnabledParams{
		CallEnabled: changed.CallEnabled, Workspace: changed.Workspace, Parent: changed.ID,
	}); err != nil {
		return i.dbErr("turn the calls of changed occurrences on or off", err)
	}
	return nil
}

// callOfOccurrence tells whether an occurrence changed on its own has a
// call: as its series does, unless it lasts all day.
func (t target) callOfOccurrence(allDay bool, params UpdateEventParams) bool {
	setIf(&allDay, params.AllDay)
	return t.event.CallEnabled && !allDay
}

// callTarget is what the call of an event, or of an occurrence of a series,
// belongs to.
func callTarget(e Event, occurrence *time.Time) chats.EventTarget {
	return chats.EventTarget{Workspace: e.Workspace, Event: e.ID, Occurrence: occurrence}
}

func sameOccurrence(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == b
	}
	return a.Equal(*b)
}
