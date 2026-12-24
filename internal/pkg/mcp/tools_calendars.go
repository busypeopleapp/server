package mcp

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"busypeople.tech/server/internal/pkg/calendars"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/guests"
	"busypeople.tech/server/internal/pkg/oauth"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

// DefaultEventsRange is how far list_events looks when not told.
const DefaultEventsRange = 7 * 24 * time.Hour

// ListCalendarsInput takes nothing.
type ListCalendarsInput struct{}

// ListCalendarsOutput are the calendars the user can see.
type ListCalendarsOutput struct {
	Calendars []Calendar `json:"calendars"`
}

// Calendar is a calendar of the workspace.
type Calendar struct {
	ID      string   `json:"id"`
	Name    string   `json:"name"`
	Kind    string   `json:"kind"            jsonschema:"personal (a member's) or shared"`
	Owner   *UserRef `json:"owner,omitempty"`
	Default bool     `json:"default"         jsonschema:"the user's own default calendar, where events go when not told"`
	Access  string   `json:"access"          jsonschema:"full, or busy when the user only sees when it is busy"`
	CanEdit bool     `json:"can_edit"`
}

// ListEventsInput is a time range of one calendar, or all.
type ListEventsInput struct {
	Calendar string `json:"calendar,omitempty" jsonschema:"a calendar id; the user's own calendars and the shared ones when empty"`
	From     string `json:"from,omitempty"     jsonschema:"start of the range (RFC 3339 or YYYY-MM-DD); now by default"`
	To       string `json:"to,omitempty"       jsonschema:"end of the range; 7 days after from by default, 366 days at most"`
}

// ListEventsOutput are the occurrences of events in the range, in order.
type ListEventsOutput struct {
	Events []Occurrence `json:"events"`
}

// Occurrence is an event, or one occurrence of a repeating event.
type Occurrence struct {
	Event             string             `json:"event"                        jsonschema:"the event id, for get_event, update_event and delete_event"`
	Calendar          string             `json:"calendar"`
	Occurrence        *string            `json:"occurrence,omitempty"         jsonschema:"for a repeating event: this occurrence's original start, to change or answer it alone"`
	Start             time.Time          `json:"start"`
	End               time.Time          `json:"end"`
	AllDay            bool               `json:"all_day,omitempty"`
	Busy              bool               `json:"busy"`
	Status            string             `json:"status"                       jsonschema:"confirmed, tentative or cancelled"`
	Title             string             `json:"title,omitempty"              jsonschema:"empty when the user only sees when the calendar is busy"`
	Location          string             `json:"location,omitempty"`
	Invitation        bool               `json:"invitation,omitempty"         jsonschema:"the user is invited"`
	Answer            string             `json:"answer,omitempty"             jsonschema:"the user's answer to the invitation"`
	HasCall           bool               `json:"has_call"                     jsonschema:"people meet in a BusyPeople call"`
	ExternalAttendees []ExternalAttendee `json:"external_attendees,omitempty" jsonschema:"who is invited by email, from outside the workspace, when the user sees who is invited"`
}

// GetEventInput designates an event.
type GetEventInput struct {
	Event string `json:"event" jsonschema:"the event id"`
}

// Event is an event, with its details.
type Event struct {
	ID                string             `json:"id"`
	Calendar          string             `json:"calendar"`
	Title             string             `json:"title"`
	Description       string             `json:"description,omitempty"`
	Location          string             `json:"location,omitempty"`
	Start             time.Time          `json:"start"`
	End               time.Time          `json:"end"`
	TimeZone          string             `json:"time_zone,omitempty"`
	AllDay            bool               `json:"all_day,omitempty"`
	Busy              bool               `json:"busy"`
	Private           bool               `json:"private,omitempty"`
	Status            string             `json:"status"`
	Recurrence        string             `json:"recurrence,omitempty"         jsonschema:"the repeat rule (RFC 5545 RRULE) of a repeating event"`
	HasCall           bool               `json:"has_call"                     jsonschema:"people meet in a BusyPeople call, opened from the event in the calendar"`
	Organizer         *UserRef           `json:"organizer,omitempty"`
	Attendees         []Attendee         `json:"attendees,omitempty"          jsonschema:"the members invited"`
	ExternalAttendees []ExternalAttendee `json:"external_attendees,omitempty" jsonschema:"who is invited by email, from outside the workspace: they get a mail with links to answer"`
	CallNote          string             `json:"call_note,omitempty"          jsonschema:"why people invited by email cannot join the call: tell the user"`
	CreatedViaApp     string             `json:"created_via_app,omitempty"    jsonschema:"the AI app the event was created with, through MCP, acting as the organizer; absent when created in BusyPeople"`
	UpdatedViaApp     string             `json:"updated_via_app,omitempty"    jsonschema:"the AI app of the event's last change, through MCP; absent when a member made it in BusyPeople"`
}

// Attendee is someone invited to an event.
type Attendee struct {
	UserRef

	Answer  string `json:"answer"            jsonschema:"needs_action, accepted, tentative or declined"`
	Comment string `json:"comment,omitempty"`
}

// ExternalAttendee is someone invited to an event by email, without an
// account in the workspace.
type ExternalAttendee struct {
	Email     string `json:"email"`
	Answer    string `json:"answer"               jsonschema:"needs_action, accepted, tentative or declined, for all of the event"`
	Comment   string `json:"comment,omitempty"`
	JoinsCall *bool  `json:"joins_call,omitempty" jsonschema:"they may join the event's call, with a link they are mailed; absent when the event has none, and in list_events"`
}

// FindFreeSlotInput looks for a member's next free time.
type FindFreeSlotInput struct {
	Member  string `json:"member,omitempty"  jsonschema:"the member's user id; the user when empty"`
	Minutes int    `json:"minutes,omitempty" jsonschema:"how long the slot must be; the workspace's default when 0"`
	From    string `json:"from,omitempty"    jsonschema:"look from this time (RFC 3339); now by default"`
}

// FreeSlot is the next free time found, within the member's work hours.
type FreeSlot struct {
	Start         *time.Time `json:"start,omitempty" jsonschema:"empty when none was found before searched_until"`
	End           *time.Time `json:"end,omitempty"`
	Minutes       int        `json:"minutes"`
	SearchedUntil time.Time  `json:"searched_until"`
}

// CreateEventInput describes a new event.
type CreateEventInput struct {
	Calendar    string    `json:"calendar,omitempty"    jsonschema:"the calendar id; the user's default calendar when empty"`
	Title       string    `json:"title"`
	Start       string    `json:"start"                 jsonschema:"when it starts (RFC 3339, or YYYY-MM-DD for an all-day event)"`
	End         string    `json:"end"                   jsonschema:"when it ends (RFC 3339, or the day after the last one for an all-day event)"`
	TimeZone    string    `json:"time_zone,omitempty"   jsonschema:"an IANA time zone like Europe/Paris; the user's by default"`
	AllDay      bool      `json:"all_day,omitempty"`
	Description string    `json:"description,omitempty"`
	Location    string    `json:"location,omitempty"`
	Recurrence  string    `json:"recurrence,omitempty"  jsonschema:"a repeat rule (RFC 5545 RRULE, like FREQ=WEEKLY;BYDAY=MO)"`
	Attendees   []string  `json:"attendees,omitempty"   jsonschema:"who to invite: user ids of members, or email addresses. The address of a member invites that member; any other one gets an invitation by email"`
	Private     bool      `json:"private,omitempty"     jsonschema:"hide its details from who only sees the calendar"`
	Call        bool      `json:"call,omitempty"        jsonschema:"people meet in a BusyPeople call (video or audio), for each occurrence of a repeating event; not for an all-day event"`
	CallGuests  *[]string `json:"call_guests,omitempty" jsonschema:"who joins the call among the people invited by email, 5 at most: their addresses. Not needed when they are 5 at most, who then all join; members always can"`
}

// UpdateEventInput changes an event: only the fields given change.
type UpdateEventInput struct {
	Event       string    `json:"event"                 jsonschema:"the event id"`
	Occurrence  string    `json:"occurrence,omitempty"  jsonschema:"for a repeating event: the occurrence to change, as list_events gives it"`
	Scope       string    `json:"scope,omitempty"       jsonschema:"for a repeating event: all (default), one (this occurrence) or following (this one and the next)"`
	Title       *string   `json:"title,omitempty"`
	Start       *string   `json:"start,omitempty"       jsonschema:"RFC 3339"`
	End         *string   `json:"end,omitempty"         jsonschema:"RFC 3339"`
	TimeZone    *string   `json:"time_zone,omitempty"`
	Description *string   `json:"description,omitempty"`
	Location    *string   `json:"location,omitempty"`
	Status      *string   `json:"status,omitempty"      jsonschema:"confirmed, tentative or cancelled"`
	Call        *bool     `json:"call,omitempty"        jsonschema:"turn the BusyPeople call of the event on or off, for the whole repeating event"`
	CallGuests  *[]string `json:"call_guests,omitempty" jsonschema:"who joins the call among the people invited by email, 5 at most: their addresses, replacing the former choice; an empty list for none"`
	Attendees   *[]string `json:"attendees,omitempty"   jsonschema:"everyone invited, as user ids of members or email addresses: replaces the whole list, external_attendees included; who is left out gets a cancellation"`
}

// DeleteEventInput designates an event, or occurrences of a repeating one.
type DeleteEventInput struct {
	Event      string `json:"event"                jsonschema:"the event id"`
	Occurrence string `json:"occurrence,omitempty" jsonschema:"for a repeating event: the occurrence to delete, as list_events gives it"`
	Scope      string `json:"scope,omitempty"      jsonschema:"for a repeating event: one (this occurrence, the default with occurrence), following (this one and the next) or all (the whole series, only when told)"`
}

// DeleteEventOutput tells what was deleted.
type DeleteEventOutput struct {
	Deleted bool   `json:"deleted"`
	Event   string `json:"event"           jsonschema:"the event id"`
	Title   string `json:"title,omitempty"`
	Scope   string `json:"scope"           jsonschema:"what was deleted: all (the event, or the whole series), one (an occurrence) or following (an occurrence and the next)"`
}

// AnswerInvitationInput answers an invitation.
type AnswerInvitationInput struct {
	Event      string `json:"event"                jsonschema:"the event id"`
	Occurrence string `json:"occurrence,omitempty" jsonschema:"for a repeating event: answer this occurrence alone"`
	Answer     string `json:"answer"               jsonschema:"accepted, tentative or declined"`
	Comment    string `json:"comment,omitempty"`
}

// registerCalendarTools adds the tools on calendars and events.
func (h *Handler) registerCalendarTools(full, read *sdk.Server) {
	addTool(h, full, read, toolSpec{
		name:        "list_calendars",
		title:       "List calendars",
		description: "Lists the calendars the user can see: their own, other members' and shared ones.",
	}, h.listCalendars)
	addTool(h, full, read, toolSpec{
		name:  "list_events",
		title: "List events",
		description: "Lists the events of a calendar (another member's too), or of the user's own calendars and " +
			"the shared ones, with the events the user is invited to, in a time range " +
			"(the next 7 days by default). Repeating events give one entry per occurrence.",
	}, h.listEvents)
	addTool(h, full, read, toolSpec{
		name:        "get_event",
		title:       "Get an event",
		description: "Gets an event with its description, repeat rule, organizer and attendees with their answers.",
	}, h.getEvent)
	addTool(h, full, read, toolSpec{
		name:  "find_free_slot",
		title: "Find a free slot",
		description: "Finds the next free time of a member (the user by default) within their work hours, " +
			"of a given length.",
	}, h.findFreeSlot)
	addTool(h, full, read, toolSpec{
		name:  "create_event",
		title: "Create an event",
		description: "Creates an event in a calendar the user can edit (their default calendar when not " +
			"told), and invites members, or anyone else by email, to it.",
		write:     true,
		openWorld: true,
	}, h.createEvent)
	addTool(h, full, read, toolSpec{
		name:  "update_event",
		title: "Update an event",
		description: "Changes an event, or occurrences of a repeating one: title, times, texts, status (cancel " +
			"it with cancelled) or attendees. Only the fields given change. Who is invited is mailed.",
		write:       true,
		openWorld:   true,
		destructive: true,
	}, h.updateEvent)
	addTool(h, full, read, toolSpec{
		name:  "delete_event",
		title: "Delete an event",
		description: "Deletes an event of a calendar the user can edit for good, or occurrences of a repeating one " +
			"(give the occurrence, or the scope all for the whole series). Who is invited is mailed a cancellation. " +
			"To keep it in the calendar as cancelled, use update_event with the status cancelled.",
		write:       true,
		openWorld:   true,
		destructive: true,
	}, h.deleteEvent)
	addTool(h, full, read, toolSpec{
		name:        "answer_invitation",
		title:       "Answer an invitation",
		description: "Answers an invitation to an event, or to one occurrence of it: accepted, tentative or declined.",
		write:       true,
	}, h.answerInvitation)
}

func (h *Handler) listCalendars(
	ctx context.Context,
	c *Caller,
	_ ListCalendarsInput,
) (ListCalendarsOutput, *oauth.Target, error) {
	list, err := h.calendars.Calendars(ctx, c.Workspace.ID(), calendarActor(c))
	if err != nil {
		return ListCalendarsOutput{}, nil, calendarError(err)
	}
	people := h.newPeople(ctx, c)
	out := ListCalendarsOutput{Calendars: make([]Calendar, 0, len(list))}
	for _, cal := range list {
		out.Calendars = append(out.Calendars, Calendar{
			ID:      cal.ID.String(),
			Name:    cal.Name,
			Kind:    string(cal.Kind),
			Owner:   people.refPtr(ctx, cal.Owner),
			Default: cal.Default && cal.Owner != nil && *cal.Owner == c.User.ID(),
			Access:  string(cal.Access),
			CanEdit: cal.CanEdit,
		})
	}
	return out, nil, nil
}

func (h *Handler) listEvents(
	ctx context.Context,
	c *Caller,
	in ListEventsInput,
) (ListEventsOutput, *oauth.Target, error) {
	from, to, err := eventsRange(in.From, in.To)
	if err != nil {
		return ListEventsOutput{}, nil, err
	}
	var ids []types.IDV7
	if in.Calendar != "" {
		id, perr := parseID("calendar", in.Calendar)
		if perr != nil {
			return ListEventsOutput{}, nil, perr
		}
		ids = []types.IDV7{id}
	} else {
		list, lerr := h.calendars.Calendars(ctx, c.Workspace.ID(), calendarActor(c))
		if lerr != nil {
			return ListEventsOutput{}, nil, calendarError(lerr)
		}
		for _, cal := range list {
			// Other members' calendars are left out: there may be many, and
			// the user's invitations show in their own calendars.
			if cal.Kind == repository.CalendarKindShared || (cal.Owner != nil && *cal.Owner == c.User.ID()) {
				ids = append(ids, cal.ID)
			}
		}
	}
	out := ListEventsOutput{Events: []Occurrence{}}
	for _, id := range ids {
		occurrences, eerr := h.calendars.Events(ctx, c.Workspace.ID(), id, from, to, calendarActor(c))
		if eerr != nil {
			return ListEventsOutput{}, nil, calendarError(eerr)
		}
		for _, o := range occurrences {
			out.Events = append(out.Events, occurrenceOut(o))
		}
	}
	slices.SortStableFunc(out.Events, func(a, b Occurrence) int { return a.Start.Compare(b.Start) })
	return out, nil, nil
}

func (h *Handler) getEvent(ctx context.Context, c *Caller, in GetEventInput) (Event, *oauth.Target, error) {
	id, err := parseID("event", in.Event)
	if err != nil {
		return Event{}, nil, err
	}
	e, err := h.calendars.Event(ctx, c.Workspace.ID(), id, calendarActor(c))
	if err != nil {
		return Event{}, nil, calendarError(err)
	}
	return h.eventOutput(ctx, c, e), eventTarget(e), nil
}

func (h *Handler) findFreeSlot(ctx context.Context, c *Caller, in FindFreeSlotInput) (FreeSlot, *oauth.Target, error) {
	member := c.User.ID()
	if in.Member != "" {
		id, err := parseID("member", in.Member)
		if err != nil {
			return FreeSlot{}, nil, err
		}
		member = id
	}
	from, err := parseOptionalTime("from", in.From)
	if err != nil {
		return FreeSlot{}, nil, err
	}
	var minutes *int
	if in.Minutes > 0 {
		minutes = &in.Minutes
	}
	slot, err := h.calendars.NextFree(ctx, c.Workspace.ID(), member, minutes, from, calendarActor(c))
	if err != nil {
		return FreeSlot{}, nil, calendarError(err)
	}
	return FreeSlot{
		Start:         slot.Start,
		End:           slot.End,
		Minutes:       slot.Minutes,
		SearchedUntil: slot.SearchedUntil,
	}, nil, nil
}

func (h *Handler) createEvent(ctx context.Context, c *Caller, in CreateEventInput) (Event, *oauth.Target, error) {
	calendar, err := h.eventCalendar(ctx, c, in.Calendar)
	if err != nil {
		return Event{}, nil, err
	}
	params := calendars.EventParams{
		Title:       strings.TrimSpace(in.Title),
		Description: in.Description,
		Location:    in.Location,
		TimeZone:    in.TimeZone,
		AllDay:      in.AllDay,
		Private:     in.Private,
		Status:      repository.CalendarEventStatusConfirmed,
		Recurrence:  in.Recurrence,
		CallEnabled: in.Call,
	}
	if params.TimeZone == "" && c.User.TimeZone() != nil {
		params.TimeZone = *c.User.TimeZone()
	}
	if params.Start, err = parseTime("start", in.Start); err != nil {
		return Event{}, nil, err
	}
	if params.End, err = parseTime("end", in.End); err != nil {
		return Event{}, nil, err
	}
	if params.Attendees, params.External, err = h.invited(ctx, c, in.Attendees, nil); err != nil {
		return Event{}, nil, err
	}
	if params.External, err = (callGuests{
		on: in.Call, external: params.External, chosen: deref(in.CallGuests),
	}).choose(c); err != nil {
		return Event{}, nil, err
	}
	e, err := h.calendars.CreateEvent(ctx, c.Workspace.ID(), calendar, params, calendarActor(c))
	if err != nil {
		return Event{}, nil, calendarError(err)
	}
	return h.eventOutput(ctx, c, e), eventTarget(e), nil
}

func (h *Handler) updateEvent(ctx context.Context, c *Caller, in UpdateEventInput) (Event, *oauth.Target, error) {
	id, err := parseID("event", in.Event)
	if err != nil {
		return Event{}, nil, err
	}
	occurrence, err := parseOptionalTime("occurrence", in.Occurrence)
	if err != nil {
		return Event{}, nil, err
	}
	scope := calendars.Scope(in.Scope)
	switch {
	case in.Scope == "":
		scope = calendars.ScopeAll
		if occurrence != nil {
			scope = calendars.ScopeOne
		}
	case scope != calendars.ScopeAll && scope != calendars.ScopeOne && scope != calendars.ScopeFollowing:
		return Event{}, nil, Invalid("scope is all, one or following")
	}
	params, err := updateEventParams(in)
	if err != nil {
		return Event{}, nil, err
	}
	if err = h.updateInvited(ctx, c, id, in, &params); err != nil {
		return Event{}, nil, err
	}
	e, err := h.calendars.UpdateEvent(ctx, c.Workspace.ID(), id, scope, occurrence, params, calendarActor(c))
	if err != nil {
		return Event{}, nil, calendarError(err)
	}
	return h.eventOutput(ctx, c, e), eventTarget(e), nil
}

func (h *Handler) deleteEvent(
	ctx context.Context,
	c *Caller,
	in DeleteEventInput,
) (DeleteEventOutput, *oauth.Target, error) {
	id, err := parseID("event", in.Event)
	if err != nil {
		return DeleteEventOutput{}, nil, err
	}
	occurrence, err := parseOptionalTime("occurrence", in.Occurrence)
	if err != nil {
		return DeleteEventOutput{}, nil, err
	}
	e, err := h.calendars.Event(ctx, c.Workspace.ID(), id, calendarActor(c))
	if err != nil {
		return DeleteEventOutput{}, nil, calendarError(err)
	}
	scope, err := deleteScope(e, calendars.Scope(in.Scope), occurrence != nil)
	if err != nil {
		return DeleteEventOutput{}, nil, err
	}
	if err = h.calendars.DeleteEvent(ctx, c.Workspace.ID(), id, scope, occurrence, calendarActor(c)); err != nil {
		return DeleteEventOutput{}, nil, calendarError(err)
	}
	target := eventTarget(e)
	return DeleteEventOutput{Deleted: true, Event: target.ID, Title: target.Label, Scope: string(scope)}, target, nil
}

// updateInvited reads who a change of an event invites, and who joins its
// call, into `params`.
func (h *Handler) updateInvited(
	ctx context.Context,
	c *Caller,
	id types.IDV7,
	in UpdateEventInput,
	params *calendars.UpdateEventParams,
) error {
	if in.Attendees == nil && in.CallGuests == nil && (in.Call == nil || !*in.Call) {
		return nil
	}
	before, err := h.calendars.Event(ctx, c.Workspace.ID(), id, calendarActor(c))
	if err != nil {
		return calendarError(err)
	}
	g := callGuests{before: before, on: before.CallEnabled, chosen: deref(in.CallGuests)}
	if in.Call != nil {
		g.on = *in.Call
	}
	if in.Attendees != nil {
		members, external, ierr := h.invited(ctx, c, *in.Attendees, before.External)
		if ierr != nil {
			return ierr
		}
		params.Attendees, g.external = &members, external
	} else {
		for _, a := range before.External {
			g.external = append(g.external, calendars.ExternalInvite{Email: a.Email})
		}
	}
	external, err := g.choose(c)
	if err != nil {
		return err
	}
	if in.Attendees != nil || in.CallGuests != nil {
		params.External = &external
	}
	return nil
}

func (h *Handler) answerInvitation(
	ctx context.Context,
	c *Caller,
	in AnswerInvitationInput,
) (Event, *oauth.Target, error) {
	id, err := parseID("event", in.Event)
	if err != nil {
		return Event{}, nil, err
	}
	occurrence, err := parseOptionalTime("occurrence", in.Occurrence)
	if err != nil {
		return Event{}, nil, err
	}
	answer := repository.CalendarAnswer(in.Answer)
	if answer == repository.CalendarAnswerNeedsAction || !answer.Valid() {
		return Event{}, nil, Invalid("answer is accepted, tentative or declined")
	}
	e, err := h.calendars.Answer(ctx, c.Workspace.ID(), id, occurrence, answer, in.Comment, calendarActor(c))
	if err != nil {
		return Event{}, nil, calendarError(err)
	}
	return h.eventOutput(ctx, c, e), eventTarget(e), nil
}

// invited reads who to invite, user ids or email addresses: the members
// (the address of one invites them as a member), and the people invited by
// email. Those not in `before` need the grant's [ScopeInvite].
func (h *Handler) invited(
	ctx context.Context,
	c *Caller,
	list []string,
	before []calendars.ExternalAttendee,
) ([]types.IDV7, []calendars.ExternalInvite, error) {
	members, external := []types.IDV7{}, []calendars.ExternalInvite{}
	var addresses []string
	for _, s := range list {
		if !strings.Contains(s, "@") {
			id, err := parseID("attendees", s)
			if err != nil {
				return nil, nil, err
			}
			members = append(members, id)
			continue
		}
		address, ok := guests.CleanAddress(s)
		if !ok {
			return nil, nil, Invalid("attendees: %q is not an email address", s)
		}
		addresses = append(addresses, address)
	}
	if len(addresses) == 0 {
		return members, external, nil
	}
	known, err := h.workspaces.ActiveMembersByEmail(ctx, c.Workspace.ID(), addresses)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to find the members to invite: %w", err)
	}
	var added []string
	for _, a := range addresses {
		invitedBefore := slices.ContainsFunc(before, func(e calendars.ExternalAttendee) bool { return e.Email == a })
		if id, ok := known[a]; ok && !invitedBefore {
			members = append(members, id)
			continue
		}
		external = append(external, calendars.ExternalInvite{Email: a})
		if !invitedBefore {
			added = append(added, a)
		}
	}
	if len(added) > 0 && !c.CanInvite() {
		return nil, nil, Denied(
			"%s: not a member of the workspace, and this app may not invite people from outside it by email: "+
				"reconnect it and approve that permission, or leave them out", strings.Join(added, ", "))
	}
	return members, external, nil
}

// eventCalendar is the calendar to create an event in: the one given, or
// the user's default calendar.
func (h *Handler) eventCalendar(ctx context.Context, c *Caller, raw string) (types.IDV7, error) {
	if raw != "" {
		return parseID("calendar", raw)
	}
	list, err := h.calendars.Calendars(ctx, c.Workspace.ID(), calendarActor(c))
	if err != nil {
		return types.IDV7{}, calendarError(err)
	}
	for _, cal := range list {
		if cal.Default && cal.Owner != nil && *cal.Owner == c.User.ID() {
			return cal.ID, nil
		}
	}
	return types.IDV7{}, Invalid("the user has no default calendar: give a calendar id")
}

// calendarActor is the caller, for the calendar access rules.
func calendarActor(c *Caller) calendars.Actor {
	return calendars.Actor{User: c.User.ID(), WorkspaceAdmin: c.Admin}
}

// eventsRange reads the range of list_events.
func eventsRange(rawFrom, rawTo string) (time.Time, time.Time, error) {
	from := time.Now()
	if rawFrom != "" {
		t, err := parseTime("from", rawFrom)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		from = t
	}
	to := from.Add(DefaultEventsRange)
	if rawTo != "" {
		t, err := parseTime("to", rawTo)
		if err != nil {
			return time.Time{}, time.Time{}, err
		}
		to = t
	}
	return from, to, nil
}

// updateEventParams converts what update_event was given.
func updateEventParams(in UpdateEventInput) (calendars.UpdateEventParams, error) {
	params := calendars.UpdateEventParams{
		Title: in.Title, Description: in.Description, Location: in.Location, TimeZone: in.TimeZone,
		CallEnabled: in.Call,
	}
	var err error
	if in.Start != nil {
		if params.Start, err = parseOptionalTime("start", *in.Start); err != nil {
			return params, err
		}
	}
	if in.End != nil {
		if params.End, err = parseOptionalTime("end", *in.End); err != nil {
			return params, err
		}
	}
	if in.Status != nil {
		s := repository.CalendarEventStatus(*in.Status)
		if !s.Valid() {
			return params, Invalid("status is confirmed, tentative or cancelled")
		}
		params.Status = &s
	}
	return params, nil
}

// occurrenceOut writes an occurrence.
func occurrenceOut(o calendars.Occurrence) Occurrence {
	out := Occurrence{
		Event:      o.Event.String(),
		Calendar:   o.Calendar.String(),
		Start:      o.Start,
		End:        o.End,
		AllDay:     o.AllDay,
		Busy:       o.Busy,
		Status:     string(o.Status),
		Invitation: o.Invitation,
	}
	if o.Series != nil {
		out.Event = o.Series.String()
	}
	if o.RecurrenceID != nil {
		out.Occurrence = new(o.RecurrenceID.Format(time.RFC3339))
	}
	if o.Invitation {
		out.Answer = string(o.Answer)
	}
	if o.Details != nil && !o.Details.Masked {
		out.Title, out.Location = o.Details.Title, o.Details.Location
		out.HasCall = o.Details.CallEnabled
		out.ExternalAttendees = externalOut(o.Details.External)
	}
	return out
}

// eventOut writes an event with its details.
func eventOut(ctx context.Context, e calendars.Event, people *people) Event {
	out := Event{
		ID:            e.ID.String(),
		Calendar:      e.Calendar.String(),
		Title:         e.Title,
		Description:   e.Description,
		Location:      e.Location,
		Start:         e.Start,
		End:           e.End,
		TimeZone:      e.TimeZone,
		AllDay:        e.AllDay,
		Busy:          e.Busy,
		Private:       e.Private,
		Status:        string(e.Status),
		Recurrence:    e.Recurrence,
		HasCall:       e.CallEnabled,
		Organizer:     people.refPtr(ctx, e.CreatedBy),
		CreatedViaApp: appName(e.CreatedViaApp),
		UpdatedViaApp: appName(e.UpdatedViaApp),
	}
	for _, a := range e.Attendees {
		if a.Hidden {
			continue
		}
		out.Attendees = append(out.Attendees, Attendee{
			UserRef: people.ref(ctx, a.User), Answer: string(a.Answer), Comment: a.Comment,
		})
	}
	out.ExternalAttendees = externalOut(e.External)
	return out
}

// externalOut writes the people invited to an event by email.
func externalOut(list []calendars.ExternalAttendee) []ExternalAttendee {
	var out []ExternalAttendee
	for _, a := range list {
		out = append(out, ExternalAttendee{Email: a.Email, Answer: string(a.Answer), Comment: a.Comment})
	}
	return out
}

// deleteScope is what delete_event deletes of an event. A repeating one is
// never deleted whole unless told: a scope left out would lose the series.
func deleteScope(e calendars.Event, scope calendars.Scope, occurrence bool) (calendars.Scope, error) {
	switch scope {
	case "", calendars.ScopeAll, calendars.ScopeOne, calendars.ScopeFollowing:
	default:
		return "", Invalid("scope is all, one or following")
	}
	switch {
	case e.Parent != nil: // An occurrence changed on its own, which its id designates.
		return cmp.Or(scope, calendars.ScopeOne), nil
	case e.Recurrence == "":
		return calendars.ScopeAll, nil
	case scope == calendars.ScopeAll:
		return scope, nil
	case !occurrence:
		return "", Invalid("this event repeats: give the occurrence to delete, as list_events gives it, " +
			"or the scope all to delete the whole series")
	}
	return cmp.Or(scope, calendars.ScopeOne), nil
}

// eventTarget is an event, for the call history.
func eventTarget(e calendars.Event) *oauth.Target {
	label := e.Title
	if e.Masked {
		label = ""
	}
	return &oauth.Target{Type: "event", ID: e.ID.String(), Label: label}
}

// calendarError tells the app why a calendar call failed, or keeps an
// unexpected error to log.
func calendarError(err error) error {
	if limit, ok := errors.AsType[*guests.LimitError](err); ok {
		return Denied("%s: try again tomorrow", limit.Error())
	}
	switch {
	case errors.Is(err, calendars.ErrInvalidAttendees):
		return Invalid("invite up to 100 people, active members and external ones together, as the event's " +
			"organizer, for the whole event (scope all)")
	case errors.Is(err, guests.ErrTooManyCallGuests):
		return Invalid("at most %d people from outside the workspace can join a call", guests.MaxCallGuests)
	case errors.Is(err, guests.ErrNoMailing):
		return Denied("mailing is turned off on this instance: only members can be invited")
	case errors.Is(err, calendars.ErrDisabled):
		return Denied("calendars are turned off in this workspace")
	case errors.Is(err, calendars.ErrNoSuchCalendar):
		return Invalid("no such calendar, or the user cannot see it")
	case errors.Is(err, calendars.ErrNoSuchEvent):
		return Invalid("no such event, or the user cannot see it")
	case errors.Is(err, calendars.ErrForbidden):
		return Denied("the user may not change this calendar or event")
	case errors.Is(err, calendars.ErrAllDayCall):
		return Invalid("an all-day event has no call: give it times, or turn the call off")
	case errors.Is(err, calendars.ErrOccurrenceCall):
		return Invalid("the call is turned on or off for the whole repeating event (scope all)")
	case errors.Is(err, calendars.ErrCallsDisabled):
		return Denied("calls need chats, which are turned off in this workspace")
	case errors.Is(err, calendars.ErrInvalidEvent):
		return Invalid("invalid event: check its title, times, time zone and texts")
	case errors.Is(err, calendars.ErrInvalidRecurrence):
		return Invalid("invalid repeat rule: an RFC 5545 RRULE, at most hourly")
	case errors.Is(err, calendars.ErrInvalidOccurrence):
		return Invalid("this event has no such occurrence")
	case errors.Is(err, calendars.ErrInvalidRange):
		return Invalid("the range must end after it starts, and last 366 days at most")
	case errors.Is(err, calendars.ErrOverlap):
		return Invalid("the event overlaps another busy one of a calendar that refuses overlaps")
	case errors.Is(err, workhours.ErrOutsideWorkHours):
		return Denied("the workspace refuses this outside working hours")
	case errors.Is(err, calendars.ErrTooManyEvents):
		return Denied("the calendar holds too many events")
	default:
		return fmt.Errorf("calendar call failed: %w", err)
	}
}

// deref is the list given; nil when it is not.
func deref(list *[]string) []string {
	if list == nil {
		return nil
	}
	return append([]string{}, *list...)
}
