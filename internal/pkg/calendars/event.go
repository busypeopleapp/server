package calendars

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

// Limits of events.
const (
	// MaxEvents is the most events (series counting once) of a calendar.
	MaxEvents = 50_000
	// MaxTitleLength, MaxLocationLength and MaxDescriptionLength bound an
	// event's texts, in characters.
	MaxTitleLength       = 200
	MaxLocationLength    = 500
	MaxDescriptionLength = 10_000
	// maxRangeRows bounds the events and series a date range reads.
	maxRangeRows = 20_000
)

// Scope is what a change of a series applies to.
type Scope string

const (
	// ScopeAll changes the whole series (the default for a series).
	ScopeAll Scope = "all"
	// ScopeOne changes one occurrence (the default for an occurrence
	// changed on its own).
	ScopeOne Scope = "one"
	// ScopeFollowing changes an occurrence and the following ones: the
	// series is cut there, and a new one goes on.
	ScopeFollowing Scope = "following"
)

// Event is an event, a series, or an occurrence of a series changed on
// its own.
type Event struct {
	Workspace types.IDV7
	ID        types.IDV7
	Calendar  types.IDV7
	// UID is the iCalendar UID, shared by a series and its changed
	// occurrences.
	UID string
	// Parent and RecurrenceID make it an occurrence changed on its own:
	// its series, and its original start.
	Parent       *types.IDV7
	RecurrenceID *time.Time
	Start        time.Time
	End          time.Time
	// LastEnd is when the last occurrence ends; nil for an endless series.
	LastEnd *time.Time
	// TimeZone is the IANA time zone a series repeats in ("UTC" for
	// all-day events, kept as dates at UTC midnight, End excluded).
	TimeZone string
	AllDay   bool
	// Busy tells whether the event makes its calendar busy (not "free").
	Busy bool
	// Private shows the event as a busy slot only, to anyone but who
	// manages its calendar.
	Private bool
	Status  repository.CalendarEventStatus
	// Recurrence is the RFC 5545 repeat rule (RRULE) of a series; ExDates
	// the occurrences it skips.
	Recurrence  string
	ExDates     []time.Time
	Title       string
	Description string
	Location    string
	// CallEnabled gives the event, or each occurrence of the series, a call.
	CallEnabled bool
	Revision    int32
	CreatedBy   *types.IDV7
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// CreatedViaApp is the AI app the event was created with,
	// UpdatedViaApp the one of its last change (nil when a member made it
	// in BusyPeople).
	CreatedViaApp *viaapp.Mark
	UpdatedViaApp *viaapp.Mark
	// Masked tells the texts were left out: a private event the reader
	// does not manage.
	Masked bool
	// Attendees are the people invited, with their answers, and
	// OccurrenceAnswers their answers to single occurrences. Loaded by
	// [Instance.Event], for its organizer, its attendees and who manages
	// its calendar.
	Attendees         []Attendee
	OccurrenceAnswers []OccurrenceAnswer
	// External are the people invited by email, for who sees the
	// attendees. Also on the occurrences of [Instance.Events] and
	// [Instance.Invitations].
	External []ExternalAttendee
}

// EventParams create an event.
type EventParams struct {
	Title       string
	Description string
	Location    string
	Start       time.Time
	End         time.Time
	// TimeZone defaults to UTC; all-day events are always in UTC.
	TimeZone string
	AllDay   bool
	// Busy defaults to true, false for all-day events.
	Busy    *bool
	Private bool
	// Status defaults to confirmed.
	Status     repository.CalendarEventStatus
	Recurrence string
	// CallEnabled gives it a call; not for an all-day event.
	CallEnabled bool
	// Attendees are the members invited; the creator is the organizer.
	Attendees []types.IDV7
	// External are the people invited by email, who are not members.
	External []ExternalInvite
}

// UpdateEventParams change an event: nil leaves a field as it is; an
// empty recurrence makes a series a single event.
type UpdateEventParams struct {
	Title       *string
	Description *string
	Location    *string
	Start       *time.Time
	End         *time.Time
	TimeZone    *string
	AllDay      *bool
	Busy        *bool
	Private     *bool
	Status      *repository.CalendarEventStatus
	Recurrence  *string
	// CallEnabled turns the call on or off, with the whole series.
	CallEnabled *bool
	// Attendees replaces who is invited: the organizer only, with the
	// whole event (scope all).
	Attendees *[]types.IDV7
	// External replaces who is invited by email, in the same way.
	External *[]ExternalInvite
}

// Event returns an event as the actor sees it; [ErrNoSuchEvent] when they
// see only when its calendar is busy.
func (i *Instance) Event(ctx context.Context, workspace, id types.IDV7, actor Actor) (Event, error) {
	return i.event(ctx, i.db.Read().GetRepository(), workspace, id, actor)
}

// EventInTx is [Instance.Event] read in a transaction, on the primary: it
// sees an event a change just made, which the replica may not have yet.
func (i *Instance) EventInTx(ctx context.Context, tx pgx.Tx, workspace, id types.IDV7, actor Actor) (Event, error) {
	return i.event(ctx, i.db.Write().GetRepository().WithTx(tx), workspace, id, actor)
}

// LocateForBot gives the calendar of an event a bot sees, read in tx: false
// when it does not see it, sees only that its calendar is busy, or the
// workspace has no calendars.
func (i *Instance) LocateForBot(
	ctx context.Context,
	tx pgx.Tx,
	workspace, bot, id types.IDV7,
) (types.IDV7, bool, error) {
	e, err := i.EventInTx(ctx, tx, workspace, id, Actor{User: bot})
	if errors.Is(err, ErrNoSuchEvent) || errors.Is(err, ErrNoSuchCalendar) || errors.Is(err, ErrDisabled) {
		return types.IDV7{}, false, nil
	}
	if err != nil {
		return types.IDV7{}, false, err
	}
	return e.Calendar, !e.Masked, nil
}

// Events returns the occurrences of a calendar's events in [from, to), at
// most [MaxOccurrences], as the actor sees them: busy slots only on a
// private calendar (free and cancelled ones left out), and for private
// events to anyone but who manages the calendar.
func (i *Instance) Events(
	ctx context.Context,
	workspace, calendar types.IDV7,
	from, to time.Time,
	actor Actor,
) ([]Occurrence, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return nil, err
	}
	if err := checkRange(from, to); err != nil {
		return nil, err
	}
	q := i.db.Read().GetRepository()
	c, err := i.calendar(ctx, q, workspace, calendar, actor, false)
	if err != nil {
		return nil, err
	}
	events, err := i.eventsInRange(ctx, q, workspace, calendar, from, to)
	if err != nil {
		return nil, err
	}
	occurrences, err := Occurrences(events, from, to, MaxOccurrences)
	if err != nil {
		return nil, err
	}
	invitations, err := i.invitations(ctx, q, c, from, to, actor.User)
	if err != nil {
		return nil, err
	}
	out := earliest(append(forReader(occurrences, c), invitations...), MaxOccurrences)
	if err = i.withExternal(ctx, q, workspace, out, func(o Occurrence) bool {
		return o.Invitation || c.CanManage || o.Details.CreatedBy != nil && *o.Details.CreatedBy == actor.User
	}); err != nil {
		return nil, err
	}
	return out, nil
}

// CreateEvent adds an event to a calendar the actor may edit.
func (i *Instance) CreateEvent(
	ctx context.Context,
	workspace, calendar types.IDV7,
	params EventParams,
	actor Actor,
) (Event, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Event{}, err
	}
	e, err := newEvent(workspace, calendar, params, actor)
	if err != nil {
		return Event{}, err
	}
	if err = i.checkCall(ctx, workspace, e.CallEnabled); err != nil {
		return Event{}, err
	}
	if err = i.workHours.CheckEvent(ctx, workspace, actor.User, e.Start, e.End, e.AllDay); err != nil {
		return Event{}, err
	}
	invited, invites, err := i.checkInvited(ctx, workspace, params, actor)
	if err != nil {
		return Event{}, err
	}
	o, err := i.begin(ctx)
	if err != nil {
		return Event{}, err
	}
	defer i.rollback(ctx, o)
	q := o.q

	c, err := i.editable(ctx, q, workspace, calendar, actor)
	if err != nil {
		return Event{}, err
	}
	n, err := q.CountCalendarEvents(
		ctx,
		&repository.CountCalendarEventsParams{Workspace: workspace, Calendar: calendar},
	)
	if err != nil {
		return Event{}, i.dbErr("count events", err)
	}
	if n >= MaxEvents {
		return Event{}, ErrTooManyEvents
	}
	e.UID = e.ID.String()
	if err = i.checkOverlap(ctx, q, c, []Event{e}); err != nil {
		return Event{}, err
	}
	row, err := q.InsertCalendarEvent(ctx, insertParams(ctx, e))
	if err != nil {
		return Event{}, i.dbErr("create an event", err)
	}
	created := eventFromDB(row)
	if err = i.invite(ctx, o, created, invited, actor); err != nil {
		return Event{}, err
	}
	if created.External, err = i.inviteExternal(ctx, o, created, invites, actor); err != nil {
		return Event{}, err
	}
	if err = i.welcomeExternal(ctx, o, created); err != nil {
		return Event{}, err
	}
	if err = i.publish(ctx, o.tx, workspace, calendar, EventEventCreated, &row.ID, invited...); err != nil {
		return Event{}, err
	}
	if err = i.commit(ctx, o); err != nil {
		return Event{}, err
	}
	kind := "single"
	if created.Recurrence != "" {
		kind = "series"
	}
	EventsCreatedTotal.Inc(kind)
	InvitationsSentTotal.Add(float64(len(invited) + len(created.External)))
	for _, u := range invited {
		created.Attendees = append(created.Attendees, Attendee{User: u, Answer: repository.CalendarAnswerNeedsAction})
	}
	return created, nil
}

// UpdateEvent changes an event of a calendar the actor may edit. For a
// series, `scope` tells what changes (all by default): the whole series,
// the occurrence starting at `occurrence` (which then becomes an event of
// its own), or that one and the following ones (a new series). The times
// given are the target's: the series', or the occurrence's. Changing the
// times or the rule of a whole series drops its skipped and changed
// occurrences. Returns the changed event (the new series, for following).
func (i *Instance) UpdateEvent(
	ctx context.Context,
	workspace, id types.IDV7,
	scope Scope,
	occurrence *time.Time,
	params UpdateEventParams,
	actor Actor,
) (Event, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Event{}, err
	}
	o, err := i.begin(ctx)
	if err != nil {
		return Event{}, err
	}
	defer i.rollback(ctx, o)
	q := o.q

	t, err := i.target(ctx, q, workspace, id, scope, occurrence, actor)
	if err != nil {
		return Event{}, err
	}
	if (params.Attendees != nil || params.External != nil) &&
		(t.scope != ScopeAll || t.event.CreatedBy == nil || *t.event.CreatedBy != actor.User) {
		return Event{}, ErrInvalidAttendees
	}
	if err = i.checkCall(
		ctx,
		workspace,
		params.CallEnabled != nil && *params.CallEnabled && !t.event.CallEnabled,
	); err != nil {
		return Event{}, err
	}
	var changed Event
	switch t.scope {
	case ScopeOne:
		changed, err = i.updateOccurrence(ctx, q, t, params)
	case ScopeFollowing:
		changed, err = i.updateFollowing(ctx, q, t, params)
	case ScopeAll:
		changed, err = i.updateWhole(ctx, q, t, params)
	}
	if err != nil {
		return Event{}, err
	}
	if err = i.updateCalls(ctx, o, t, changed, actor); err != nil {
		return Event{}, err
	}
	invited, err := i.afterUpdate(ctx, o, t, changed, params, actor)
	if err != nil {
		return Event{}, err
	}
	if params.Attendees != nil || params.External != nil {
		if err = i.loadInvited(ctx, o.q, &changed); err != nil {
			return Event{}, err
		}
	}
	if err = i.publish(ctx, o.tx, workspace, t.calendar.ID, EventEventUpdated, &changed.ID, invited...); err != nil {
		return Event{}, err
	}
	if err = i.commit(ctx, o); err != nil {
		return Event{}, err
	}
	EventsUpdatedTotal.Inc(string(t.scope))
	return changed, nil
}

// DeleteEvent deletes an event of a calendar the actor may edit. For a
// series, `scope` tells what goes (all by default): the whole series, the
// occurrence starting at `occurrence`, or that one and the following ones.
func (i *Instance) DeleteEvent(
	ctx context.Context,
	workspace, id types.IDV7,
	scope Scope,
	occurrence *time.Time,
	actor Actor,
) error {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return err
	}
	o, err := i.begin(ctx)
	if err != nil {
		return err
	}
	defer i.rollback(ctx, o)
	q := o.q

	t, err := i.target(ctx, q, workspace, id, scope, occurrence, actor)
	if err != nil {
		return err
	}
	series := t.event
	attendees, _, err := i.attendees(ctx, q, workspace, []types.IDV7{series.ID})
	if err != nil {
		return err
	}
	external, err := i.external(ctx, q, workspace, []types.IDV7{series.ID})
	if err != nil {
		return err
	}
	told := invitees(attendees[series.ID], actor.User)
	if err = i.notify(ctx, o, series, mails.CalendarCancelled, told, t.occurrence, false); err != nil {
		return err
	}
	if err = i.chats.EndEventCalls(ctx, o.tx, callTarget(series, t.occurrence), t.scope == ScopeFollowing,
		actor.User); err != nil {
		return err
	}
	gone, err := i.deleteScope(ctx, q, t, &series)
	if err != nil {
		return err
	}
	if err = i.uninviteExternal(ctx, o, series, gone, t.occurrence, external[series.ID]); err != nil {
		return err
	}
	if err = i.publish(ctx, o.tx, workspace, t.calendar.ID, EventEventDeleted, &series.ID, told...); err != nil {
		return err
	}
	if err = i.commit(ctx, o); err != nil {
		return err
	}
	EventsDeletedTotal.Inc(string(t.scope))
	return nil
}

// newEvent is the event a member adds to a calendar, checked.
func newEvent(workspace, calendar types.IDV7, params EventParams, actor Actor) (Event, error) {
	e := Event{
		ID:          types.NewIDV7Random(),
		Workspace:   workspace,
		Calendar:    calendar,
		Title:       params.Title,
		Description: params.Description,
		Location:    params.Location,
		Start:       params.Start,
		End:         params.End,
		TimeZone:    params.TimeZone,
		AllDay:      params.AllDay,
		Busy:        !params.AllDay,
		Private:     params.Private,
		Status:      params.Status,
		Recurrence:  params.Recurrence,
		CallEnabled: params.CallEnabled,
		CreatedBy:   &actor.User,
	}
	if params.Busy != nil {
		e.Busy = *params.Busy
	}
	return e, e.normalize()
}

// deleteScope deletes what a scope tells of an event or of a series, which
// it updates: whether nothing of it is left.
func (i *Instance) deleteScope(ctx context.Context, q repository.Querier, t target, series *Event) (bool, error) {
	switch t.scope {
	case ScopeOne:
		if !slices.ContainsFunc(series.ExDates, t.occurrence.Equal) {
			series.ExDates = append(series.ExDates, *t.occurrence)
		}
		if t.override != nil {
			if err := i.deleteRow(ctx, q, series.Workspace, t.override.ID); err != nil {
				return false, err
			}
		}
		return false, i.updateRow(ctx, q, series)
	case ScopeFollowing:
		return i.cutSeries(ctx, q, series, *t.occurrence)
	case ScopeAll:
	}
	return true, i.deleteRow(ctx, q, series.Workspace, series.ID)
}

// invite makes `invited` the attendees of a new event, and mails and
// notifies them.
func (i *Instance) invite(ctx context.Context, o *op, e Event, invited []types.IDV7, actor Actor) error {
	if len(invited) == 0 {
		return nil
	}
	if _, _, err := i.setAttendees(ctx, o, e, invited); err != nil {
		return err
	}
	if err := i.notify(ctx, o, e, mails.CalendarInvited, invited, nil, false); err != nil {
		return err
	}
	return i.notifyInvited(ctx, o, e, invited, actor)
}

// target is what a change of an event applies to: the event itself, or
// for an occurrence its series (locked), the occurrence and its changed
// version if any.
type target struct {
	calendar   Calendar
	event      Event
	scope      Scope
	occurrence *time.Time
	override   *Event
}

// target loads, locks and checks what a change applies to. An occurrence
// changed on its own is changed as one occurrence of its series, unless
// told otherwise.
func (i *Instance) target(
	ctx context.Context,
	q repository.Querier,
	workspace, id types.IDV7,
	scope Scope,
	occurrence *time.Time,
	actor Actor,
) (target, error) {
	row, err := q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return target{}, ErrNoSuchEvent
	}
	if err != nil {
		return target{}, i.dbErr("load an event", err)
	}
	c, err := i.editable(ctx, q, workspace, row.Calendar, actor)
	if err != nil {
		return target{}, err
	}
	seriesID := row.ID
	if row.Parent.Valid {
		seriesID = row.Parent.IDV7
		occurrence = db.ToTimePTR(row.RecurrenceID)
		if scope == "" {
			scope = ScopeOne
		}
	}
	locked, err := q.SelectCalendarEventForUpdate(ctx, &repository.SelectCalendarEventForUpdateParams{
		Workspace: workspace, ID: seriesID,
	})
	if db.IsErrNotFound(err) {
		return target{}, ErrNoSuchEvent
	}
	if err != nil {
		return target{}, i.dbErr("lock an event", err)
	}
	t := target{calendar: c, event: eventFromDB(locked), scope: scope}
	if t.event.Private && !c.CanManage {
		return target{}, ErrForbidden
	}
	if t.event.Recurrence == "" || scope == "" || scope == ScopeAll {
		t.scope = ScopeAll
		return t, nil
	}
	if scope != ScopeOne && scope != ScopeFollowing {
		return target{}, ErrInvalidOccurrence
	}
	if occurrence == nil {
		return target{}, ErrInvalidOccurrence
	}
	at := occurrence.Truncate(time.Second)
	t.occurrence = &at
	over, err := q.SelectCalendarEventOverride(ctx, &repository.SelectCalendarEventOverrideParams{
		Workspace: workspace, Parent: seriesID, RecurrenceID: at,
	})
	switch {
	case err == nil:
		t.override = new(eventFromDB(over))
	case !db.IsErrNotFound(err):
		return target{}, i.dbErr("load a changed occurrence", err)
	}
	rule, err := ParseRecurrence(t.event.Recurrence, t.event.Start, t.event.TimeZone)
	if err != nil {
		return target{}, err
	}
	if t.override == nil && (!isOccurrence(rule, at) || slices.ContainsFunc(t.event.ExDates, at.Equal)) {
		return target{}, ErrInvalidOccurrence
	}
	return t, nil
}

// updateWhole changes an event, a whole series or an occurrence row.
func (i *Instance) updateWhole(
	ctx context.Context,
	q repository.Querier,
	t target,
	params UpdateEventParams,
) (Event, error) {
	before := t.event
	e := before
	if err := e.apply(params); err != nil {
		return Event{}, err
	}
	if before.Recurrence != "" &&
		(!e.Start.Equal(before.Start) || e.Recurrence != before.Recurrence || e.TimeZone != before.TimeZone) {
		e.ExDates = nil
		if err := q.DeleteCalendarEventOverridesFrom(ctx, &repository.DeleteCalendarEventOverridesFromParams{
			Workspace: e.Workspace, Parent: e.ID, RangeFrom: time.Time{},
		}); err != nil {
			return Event{}, i.dbErr("drop changed occurrences", err)
		}
	}
	if err := i.checkOverlap(ctx, q, t.calendar, []Event{e}); err != nil {
		return Event{}, err
	}
	if err := i.updateRow(ctx, q, &e); err != nil {
		return Event{}, err
	}
	return e, nil
}

// updateOccurrence changes one occurrence of a series: its row of its own,
// made from the series the first time.
func (i *Instance) updateOccurrence(
	ctx context.Context,
	q repository.Querier,
	t target,
	params UpdateEventParams,
) (Event, error) {
	if params.Recurrence != nil && *params.Recurrence != "" {
		return Event{}, ErrInvalidRecurrence
	}
	if params.CallEnabled != nil && *params.CallEnabled != t.event.CallEnabled {
		return Event{}, ErrOccurrenceCall
	}
	params.CallEnabled = nil
	if t.override != nil {
		e := *t.override
		e.CallEnabled = t.callOfOccurrence(e.AllDay, params)
		if err := e.apply(params); err != nil {
			return Event{}, err
		}
		if err := i.checkOverlap(ctx, q, t.calendar, []Event{e}); err != nil {
			return Event{}, err
		}
		return e, i.updateRow(ctx, q, &e)
	}
	e := t.event
	e.ID, e.Parent, e.RecurrenceID = types.NewIDV7Random(), new(t.event.ID), t.occurrence
	e.Start, e.End = *t.occurrence, t.occurrence.Add(t.event.End.Sub(t.event.Start))
	e.Recurrence, e.ExDates = "", nil
	e.CallEnabled = t.callOfOccurrence(e.AllDay, params)
	if err := e.apply(params); err != nil {
		return Event{}, err
	}
	if err := i.checkOverlap(ctx, q, t.calendar, []Event{e}); err != nil {
		return Event{}, err
	}
	row, err := q.InsertCalendarEvent(ctx, insertParams(ctx, e))
	if err != nil {
		return Event{}, i.dbErr("change an occurrence", err)
	}
	return eventFromDB(row), nil
}

// updateFollowing cuts a series before an occurrence and starts a new one
// there, changed.
func (i *Instance) updateFollowing(
	ctx context.Context,
	q repository.Querier,
	t target,
	params UpdateEventParams,
) (Event, error) {
	rule, err := ParseRecurrence(t.event.Recurrence, t.event.Start, t.event.TimeZone)
	if err != nil {
		return Event{}, err
	}
	_, tail := cutRule(rule, *t.occurrence)
	if tail == "" {
		return i.updateWhole(ctx, q, t, params)
	}
	next := t.event
	next.ID = types.NewIDV7Random()
	next.UID = next.ID.String()
	next.Start, next.End = *t.occurrence, t.occurrence.Add(t.event.End.Sub(t.event.Start))
	next.Recurrence = tail
	next.ExDates = slices.DeleteFunc(slices.Clone(t.event.ExDates), t.occurrence.After)
	if err = next.apply(params); err != nil {
		return Event{}, err
	}
	series := t.event
	if _, err = i.cutSeries(ctx, q, &series, *t.occurrence); err != nil {
		return Event{}, err
	}
	if err = i.checkOverlap(ctx, q, t.calendar, []Event{next}); err != nil {
		return Event{}, err
	}
	row, err := q.InsertCalendarEvent(ctx, insertParams(ctx, next))
	if err != nil {
		return Event{}, i.dbErr("start a series", err)
	}
	return eventFromDB(row), nil
}

// cutSeries ends a series before an occurrence: its changed and skipped
// occurrences from there go. Cut at its first occurrence, it goes: true.
func (i *Instance) cutSeries(
	ctx context.Context,
	q repository.Querier,
	series *Event,
	at time.Time,
) (bool, error) {
	rule, err := ParseRecurrence(series.Recurrence, series.Start, series.TimeZone)
	if err != nil {
		return false, err
	}
	head, _ := cutRule(rule, at)
	if head == "" {
		return true, i.deleteRow(ctx, q, series.Workspace, series.ID)
	}
	if err = q.DeleteCalendarEventOverridesFrom(ctx, &repository.DeleteCalendarEventOverridesFromParams{
		Workspace: series.Workspace, Parent: series.ID, RangeFrom: at,
	}); err != nil {
		return false, i.dbErr("drop changed occurrences", err)
	}
	series.Recurrence = head
	series.ExDates = slices.DeleteFunc(series.ExDates, func(d time.Time) bool { return !d.Before(at) })
	if err = series.normalize(); err != nil {
		return false, err
	}
	return false, i.updateRow(ctx, q, series)
}

// editable loads and locks a calendar the actor may change the events of.
func (i *Instance) editable(
	ctx context.Context,
	q repository.Querier,
	workspace, calendar types.IDV7,
	actor Actor,
) (Calendar, error) {
	c, err := i.calendar(ctx, q, workspace, calendar, actor, true)
	if err != nil {
		return Calendar{}, err
	}
	if !c.CanEdit {
		return Calendar{}, ErrForbidden
	}
	return c, nil
}

// checkOverlap refuses, in a calendar refusing overlaps, busy events that
// would overlap others within [MaxRange] of their start. `changed` are the
// new or changed rows, which replace theirs.
func (i *Instance) checkOverlap(ctx context.Context, q repository.Querier, c Calendar, changed []Event) error {
	if !c.NoOverlap || len(changed) == 0 {
		return nil
	}
	from := changed[0].Start
	for _, e := range changed[1:] {
		if e.Start.Before(from) {
			from = e.Start
		}
	}
	to := from.Add(MaxRange)
	events, err := i.eventsInRange(ctx, q, c.Workspace, c.ID, from, to)
	if err != nil {
		return err
	}
	mine := map[types.IDV7]bool{}
	for _, e := range changed {
		mine[e.ID] = true
	}
	events = slices.DeleteFunc(events, func(e Event) bool { return mine[e.ID] })
	events = append(events, changed...)
	occurrences, err := Occurrences(events, from, to, maxRangeRows)
	if err != nil {
		return err
	}
	if busyOverlap(occurrences, mine) {
		return ErrOverlap
	}
	return nil
}

// eventsInRange loads a calendar's events and series that may have an
// occurrence in [from, to), with the changed occurrences of those series.
func (i *Instance) eventsInRange(
	ctx context.Context,
	q repository.Querier,
	workspace, calendar types.IDV7,
	from, to time.Time,
) ([]Event, error) {
	from, to = from.Add(-allDaySlack), to.Add(allDaySlack)
	rows, err := q.SelectCalendarEventsInRange(ctx, &repository.SelectCalendarEventsInRangeParams{
		Workspace: workspace, Calendar: calendar, RangeFrom: from, RangeTo: to, MaxRows: maxRangeRows,
	})
	if err != nil {
		return nil, i.dbErr("list events", err)
	}
	parents := make([]types.IDV7, 0, len(rows))
	for _, r := range rows {
		if r.Rrule.Valid {
			parents = append(parents, r.ID)
		}
	}
	overrides, err := q.SelectCalendarEventOverrides(ctx, &repository.SelectCalendarEventOverridesParams{
		Workspace: workspace, Calendar: calendar, Parents: parents, RangeFrom: from, RangeTo: to,
	})
	if err != nil {
		return nil, i.dbErr("list changed occurrences", err)
	}
	out := make([]Event, 0, len(rows)+len(overrides))
	for _, r := range append(rows, overrides...) {
		out = append(out, eventFromDB(r))
	}
	return out, nil
}

func (i *Instance) updateRow(ctx context.Context, q repository.Querier, e *Event) error {
	app, appName := viaapp.Columns(ctx)
	row, err := q.UpdateCalendarEvent(ctx, &repository.UpdateCalendarEventParams{
		Workspace: e.Workspace, ID: e.ID, StartsAt: e.Start, EndsAt: e.End, LastEndsAt: db.FromTimePTR(e.LastEnd),
		TimeZone: e.TimeZone, AllDay: e.AllDay, Busy: e.Busy, Private: e.Private, Status: e.Status,
		Rrule: db.NullString(e.Recurrence), Exdates: nonNilTimes(e.ExDates), Title: e.Title,
		Description: e.Description, Location: e.Location, CallEnabled: e.CallEnabled,
		ViaApp: app, ViaAppName: appName,
	})
	if err != nil {
		return i.dbErr("update an event", err)
	}
	*e = eventFromDB(row)
	return nil
}

func (i *Instance) deleteRow(ctx context.Context, q repository.Querier, workspace, id types.IDV7) error {
	if _, err := q.DeleteCalendarEvent(ctx, &repository.DeleteCalendarEventParams{
		Workspace: workspace, ID: id,
	}); err != nil {
		return i.dbErr("delete an event", err)
	}
	return nil
}

// apply changes an event with what is given, and checks the result.
func (e *Event) apply(p UpdateEventParams) error {
	setIf(&e.Title, p.Title)
	setIf(&e.Description, p.Description)
	setIf(&e.Location, p.Location)
	setIf(&e.Start, p.Start)
	setIf(&e.End, p.End)
	setIf(&e.TimeZone, p.TimeZone)
	setIf(&e.AllDay, p.AllDay)
	setIf(&e.Busy, p.Busy)
	setIf(&e.Private, p.Private)
	setIf(&e.Status, p.Status)
	setIf(&e.Recurrence, p.Recurrence)
	setIf(&e.CallEnabled, p.CallEnabled)
	return e.normalize()
}

// normalize checks an event and fills what follows from it: defaults,
// times to the second, its last end.
func (e *Event) normalize() error {
	e.Title = strings.TrimSpace(e.Title)
	if e.Title == "" || utf8.RuneCountInString(e.Title) > MaxTitleLength ||
		utf8.RuneCountInString(e.Location) > MaxLocationLength ||
		utf8.RuneCountInString(e.Description) > MaxDescriptionLength {
		return ErrInvalidEvent
	}
	if e.Status == "" {
		e.Status = repository.CalendarEventStatusConfirmed
	}
	if !e.Status.Valid() {
		return ErrInvalidEvent
	}
	e.Start, e.End = e.Start.Truncate(time.Second).UTC(), e.End.Truncate(time.Second).UTC()
	if e.AllDay && e.CallEnabled {
		return ErrAllDayCall
	}
	if e.AllDay {
		e.TimeZone = time.UTC.String()
		if !isMidnight(e.Start) || !isMidnight(e.End) || !e.End.After(e.Start) {
			return ErrInvalidEvent
		}
	}
	if e.TimeZone == "" {
		e.TimeZone = time.UTC.String()
	}
	if _, err := time.LoadLocation(e.TimeZone); err != nil {
		return ErrInvalidEvent
	}
	if e.End.Before(e.Start) || e.End.Sub(e.Start) > MaxRange {
		return ErrInvalidEvent
	}
	e.Recurrence = strings.TrimPrefix(strings.TrimSpace(e.Recurrence), "RRULE:")
	if e.Recurrence == "" {
		e.ExDates = nil
		e.LastEnd = new(e.End)
		return nil
	}
	if e.Parent != nil {
		return ErrInvalidRecurrence
	}
	rule, err := ParseRecurrence(e.Recurrence, e.Start, e.TimeZone)
	if err != nil {
		return err
	}
	e.LastEnd = seriesEnd(rule, e.End.Sub(e.Start))
	return nil
}

// forReader leaves out the texts of a private event for a reader who does
// not manage its calendar.
func (e *Event) forReader(c Calendar) Event {
	out := *e
	if out.Private && !c.CanManage {
		out.Title, out.Description, out.Location, out.Masked, out.CallEnabled = "", "", "", true, false
	}
	return out
}

// forReader keeps what a reader sees of occurrences: busy slots only on a
// private calendar and for private events (free and cancelled ones left
// out), all of them otherwise.
func forReader(occurrences []Occurrence, c Calendar) []Occurrence {
	out := make([]Occurrence, 0, len(occurrences))
	for _, o := range occurrences {
		if c.Access == AccessBusy || (o.Details.Private && !c.CanManage) {
			if !o.Busy || o.Status == repository.CalendarEventStatusCancelled {
				continue
			}
			o.Details = nil
		}
		out = append(out, o)
	}
	return out
}

// busyOverlap tells whether a busy occurrence of `mine` overlaps a busy
// one of the others.
func busyOverlap(occurrences []Occurrence, mine map[types.IDV7]bool) bool {
	var endMine, endOthers time.Time
	for _, o := range occurrences {
		if !o.Busy || o.Status == repository.CalendarEventStatusCancelled || !o.End.After(o.Start) {
			continue
		}
		own := mine[o.Event]
		if own && o.Start.Before(endOthers) || !own && o.Start.Before(endMine) {
			return true
		}
		if own && o.End.After(endMine) {
			endMine = o.End
		}
		if !own && o.End.After(endOthers) {
			endOthers = o.End
		}
	}
	return false
}

func checkRange(from, to time.Time) error {
	if !to.After(from) || to.Sub(from) > MaxRange {
		return ErrInvalidRange
	}
	return nil
}

// insertParams are the columns of a new event row, written with the AI app
// of the context, if any.
func insertParams(ctx context.Context, e Event) *repository.InsertCalendarEventParams {
	app, appName := viaapp.Columns(ctx)
	return &repository.InsertCalendarEventParams{
		ViaApp: app, ViaAppName: appName,
		Workspace: e.Workspace, ID: e.ID, Calendar: e.Calendar, Uid: e.UID,
		Parent: types.NewNullIDV7FromIDV7(e.Parent), RecurrenceID: db.FromTimePTR(e.RecurrenceID),
		StartsAt: e.Start, EndsAt: e.End, LastEndsAt: db.FromTimePTR(e.LastEnd), TimeZone: e.TimeZone,
		AllDay: e.AllDay, Busy: e.Busy, Private: e.Private, Status: e.Status, Rrule: db.NullString(e.Recurrence),
		Exdates: nonNilTimes(e.ExDates), Title: e.Title, Description: e.Description, Location: e.Location,
		CreatedBy: types.NewNullIDV7FromIDV7(e.CreatedBy), CallEnabled: e.CallEnabled,
	}
}

func eventFromDB(r *repository.CalendarsEvent) Event {
	return Event{
		Workspace:    r.Workspace,
		ID:           r.ID,
		Calendar:     r.Calendar,
		UID:          r.Uid,
		Parent:       idPTR(r.Parent),
		RecurrenceID: db.ToTimePTR(r.RecurrenceID),
		Start:        r.StartsAt.UTC(),
		End:          r.EndsAt.UTC(),
		LastEnd:      db.ToTimePTR(r.LastEndsAt),
		TimeZone:     r.TimeZone,
		AllDay:       r.AllDay,
		Busy:         r.Busy,
		Private:      r.Private,
		Status:       r.Status,
		Recurrence:   db.ToString(r.Rrule),
		ExDates:      r.Exdates,
		Title:        r.Title,
		Description:  r.Description,
		Location:     r.Location,
		CallEnabled:  r.CallEnabled,
		Revision:     r.Revision,
		CreatedBy:    idPTR(r.CreatedBy),
		CreatedAt:    r.CreatedAt,
		UpdatedAt:    r.UpdatedAt,

		CreatedViaApp: viaapp.FromColumns(r.CreatedViaApp, r.CreatedViaAppName),
		UpdatedViaApp: viaapp.FromColumns(r.UpdatedViaApp, r.UpdatedViaAppName),
	}
}

func isMidnight(t time.Time) bool {
	return t.Equal(t.Truncate(24 * time.Hour))
}

func nonNilTimes(t []time.Time) []time.Time {
	if t == nil {
		return []time.Time{}
	}
	return t
}

func setIf[T any](dst *T, v *T) {
	if v != nil {
		*dst = *v
	}
}

// event is Event, read with q.
func (i *Instance) event(
	ctx context.Context,
	q repository.Querier,
	workspace, id types.IDV7,
	actor Actor,
) (Event, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return Event{}, err
	}
	row, err := q.SelectCalendarEvent(ctx, &repository.SelectCalendarEventParams{Workspace: workspace, ID: id})
	if db.IsErrNotFound(err) {
		return Event{}, ErrNoSuchEvent
	}
	if err != nil {
		return Event{}, i.dbErr("load an event", err)
	}
	c, err := i.calendar(ctx, q, workspace, row.Calendar, actor, false)
	if err != nil {
		return Event{}, err
	}
	e := eventFromDB(row)
	series := e.ID
	if e.Parent != nil {
		series = *e.Parent
	}
	attendees, answers, err := i.attendees(ctx, q, workspace, []types.IDV7{series})
	if err != nil {
		return Event{}, err
	}
	invited := slices.ContainsFunc(attendees[series], func(a Attendee) bool { return a.User == actor.User })
	if c.Access == AccessBusy && !invited {
		return Event{}, ErrNoSuchEvent
	}
	out := e
	if !invited {
		out = e.forReader(c)
	}
	if invited || c.CanManage || (e.CreatedBy != nil && *e.CreatedBy == actor.User) {
		external, extErr := i.external(ctx, q, workspace, []types.IDV7{series})
		if extErr != nil {
			return Event{}, extErr
		}
		out.Attendees, out.OccurrenceAnswers = attendees[series], answers[series]
		out.External = external[series]
	}
	return out, nil
}

// loadInvited loads who is invited to an event or a series, with their
// answers.
func (i *Instance) loadInvited(ctx context.Context, q repository.Querier, e *Event) error {
	attendees, answers, err := i.attendees(ctx, q, e.Workspace, []types.IDV7{e.ID})
	if err != nil {
		return err
	}
	external, err := i.external(ctx, q, e.Workspace, []types.IDV7{e.ID})
	if err != nil {
		return err
	}
	e.Attendees, e.OccurrenceAnswers, e.External = attendees[e.ID], answers[e.ID], external[e.ID]
	return nil
}
