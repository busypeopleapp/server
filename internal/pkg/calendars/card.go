package calendars

import (
	"context"
	"slices"
	"time"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Card is an event, or an occurrence of a series, as a reader sees it when
// another item shows it (an event card in a document).
type Card struct {
	// Event is the event (the occurrence's own row when it was changed on
	// its own), its texts left out when BusyOnly.
	Event Event
	// Start and End are the occurrence's.
	Start time.Time
	End   time.Time
	// BusyOnly tells the reader sees only when it is busy: on a private
	// calendar, or a private event, they do not manage or are not invited
	// to. Its texts are left out.
	BusyOnly bool
	// Hidden tells the reader sees nothing of it: a free or cancelled event
	// they would see busy slots of only.
	Hidden bool
	// Cancelled tells the event, or the occurrence, is cancelled or
	// skipped.
	Cancelled bool
}

// Card returns an event as the actor sees it, or one occurrence of a
// series (`occurrence`, its original start; nil for the event itself):
// [ErrNoSuchEvent] when there is none, [ErrInvalidOccurrence] when the
// series has no occurrence at that start.
func (i *Instance) Card(
	ctx context.Context,
	workspace, id types.IDV7,
	occurrence *time.Time,
	actor Actor,
) (Card, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Card{}, err
	}
	q := i.db.Read().GetRepository()
	row, err := q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return Card{}, ErrNoSuchEvent
	}
	if err != nil {
		return Card{}, i.dbErr("load an event", err)
	}
	e := eventFromDB(row)
	out := Card{Start: e.Start, End: e.End}
	if occurrence != nil && e.Recurrence != "" {
		if out, e, err = i.occurrenceCard(ctx, q, e, *occurrence); err != nil {
			return Card{}, err
		}
	}
	out.Cancelled = out.Cancelled || e.Status == repository.CalendarEventStatusCancelled

	c, err := i.calendar(ctx, q, workspace, e.Calendar, actor, false)
	if err != nil {
		return Card{}, err
	}
	series := e.ID
	if e.Parent != nil {
		series = *e.Parent
	}
	attendees, _, err := i.attendees(ctx, q, workspace, []types.IDV7{series})
	if err != nil {
		return Card{}, err
	}
	invited := slices.ContainsFunc(attendees[series], func(a Attendee) bool { return a.User == actor.User })
	if !invited && (c.Access == AccessBusy || (e.Private && !c.CanManage)) {
		out.BusyOnly = true
		out.Hidden = !e.Busy || out.Cancelled
		e.Title, e.Description, e.Location, e.Masked = "", "", "", true
	}
	out.Event = e
	return out, nil
}

// occurrenceCard returns the card of an occurrence of a series, and the
// event it shows: the occurrence's own row when it was changed on its own,
// the series otherwise.
func (i *Instance) occurrenceCard(
	ctx context.Context,
	q repository.Querier,
	series Event,
	at time.Time,
) (Card, Event, error) {
	duration := series.End.Sub(series.Start)
	out := Card{Start: at, End: at.Add(duration)}
	if slices.ContainsFunc(series.ExDates, at.Equal) {
		out.Cancelled = true
		return out, series, nil
	}
	row, err := q.SelectCalendarEventOverride(ctx, &repository.SelectCalendarEventOverrideParams{
		Workspace: series.Workspace, Parent: series.ID, RecurrenceID: at,
	})
	if err == nil {
		changed := eventFromDB(row)
		return Card{Start: changed.Start, End: changed.End}, changed, nil
	}
	if !db.IsErrNotFound(err) {
		return Card{}, Event{}, i.dbErr("load an occurrence", err)
	}
	rule, err := ParseRecurrence(series.Recurrence, series.Start, series.TimeZone)
	if err != nil {
		return Card{}, Event{}, err
	}
	if !isOccurrence(rule, at) {
		return Card{}, Event{}, ErrInvalidOccurrence
	}
	return out, series, nil
}
