package calendars

import (
	"bytes"
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/emersion/go-ical"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// feedProductID names the server in the documents it writes.
const feedProductID = "-//BusyPeople//Calendars//EN"

// feedWriter writes a feed's iCalendar document, in its member's
// language.
type feedWriter struct {
	cal *ical.Calendar
	loc i18n.Locale
	now time.Time
	// names name the organizers and attendees, by user.
	names map[types.IDV7]string
	// attendees and answers are those of the series and events written,
	// by event.
	attendees map[types.IDV7][]Attendee
	answers   map[types.IDV7][]OccurrenceAnswer
}

func newFeedWriter(loc i18n.Locale, now time.Time) *feedWriter {
	cal := ical.NewCalendar()
	cal.Props.SetText(ical.PropVersion, "2.0")
	cal.Props.SetText(ical.PropProductID, feedProductID)
	cal.Props.SetText(ical.PropCalendarScale, "GREGORIAN")
	cal.Props.SetText(ical.PropMethod, "PUBLISH")
	refresh := ical.NewProp(ical.PropRefreshInterval)
	refresh.SetDuration(time.Hour)
	refresh.Params.Set(ical.ParamValue, string(ical.ValueDuration))
	cal.Props.Set(refresh)
	xText(cal.Props, "X-PUBLISHED-TTL", "PT1H")
	return &feedWriter{cal: cal, loc: loc, now: now, names: map[types.IDV7]string{}}
}

// single makes the document one sent once, not a feed to refresh.
func (w *feedWriter) single() {
	w.cal.Props.Del(ical.PropRefreshInterval)
	w.cal.Props.Del("X-PUBLISHED-TTL")
}

// shared writes an event, a series or one of its changed occurrences, for
// people outside the workspace: without its description, but with the link to
// its call and a `note` telling it, when given. Not every calendar app shows
// the link alone.
func (w *feedWriter) shared(e, series Event, link, note string) {
	e.Description = note
	// A changed occurrence counts its own revisions: never below its
	// series', which calendar apps may have seen.
	e.Revision = max(e.Revision, series.Revision)
	w.event(e, series, false, nil)
	if link != "" {
		prop := ical.NewProp(ical.PropURL)
		prop.Value = link
		w.cal.Children[len(w.cal.Children)-1].Props.Set(prop)
	}
}

// writeCalendarFeed writes a calendar's events in the feed's window, as
// its member reads them, with the invitations of a default calendar.
func (i *Instance) writeCalendarFeed(ctx context.Context, q repository.Querier, w *feedWriter, c Calendar) error {
	name := c.Name
	if name == "" && c.Default {
		name = w.loc.Get("Default")
	}
	xText(w.cal.Props, "X-WR-CALNAME", name)
	if c.Color != "" {
		w.cal.Props.SetText(ical.PropColor, c.Color)
	}
	from, to := w.now.Add(-feedPast), w.now.Add(feedFuture)
	events, err := i.eventsInRange(ctx, q, c.Workspace, c.ID, from, to)
	if err != nil {
		return err
	}
	var invited []Event
	if c.Default && c.Owner != nil {
		if invited, _, err = i.invitedEvents(ctx, q, c.Workspace, *c.Owner, from, to, false, &c.ID); err != nil {
			return err
		}
	}
	ids := make([]types.IDV7, 0, len(events)+len(invited))
	for _, e := range append(events, invited...) {
		if e.Parent == nil {
			ids = append(ids, e.ID)
		}
	}
	if w.attendees, w.answers, err = i.attendees(ctx, q, c.Workspace, ids); err != nil {
		return err
	}
	i.nameAttendees(ctx, c.Workspace, w, append(events, invited...))
	masked := func(e Event) bool { return e.Private && !c.CanManage }
	w.events(events, masked, nil)
	w.events(invited, func(Event) bool { return false }, c.Owner)
	return nil
}

// writeProjectFeed writes a project's calendar in the feed's window: due
// dates and sprints as all-day items, read-only.
func (i *Instance) writeProjectFeed(ctx context.Context, w *feedWriter, p projects.Project) error {
	xText(w.cal.Props, "X-WR-CALNAME", p.Name())
	items, err := i.projectItems(ctx, p, w.now.Add(-feedPast), w.now.Add(feedFuture))
	if err != nil {
		return err
	}
	for _, it := range items {
		ev := ical.NewEvent()
		var uid, title string
		switch it.Kind {
		case ProjectItemSprint:
			uid = fmt.Sprintf("sprint-%d-%s", it.Number, p.ID())
			title = w.loc.Get("Sprint %d", it.Number)
		case ProjectItemTask:
			uid, title = fmt.Sprintf("task-%s", it.ID), fmt.Sprintf("#%d %s", it.Number, it.Title)
		case ProjectItemMilestone:
			uid, title = fmt.Sprintf("milestone-%s", it.ID), it.Title
		}
		if it.Done {
			title = "✓ " + title
		}
		ev.Props.SetText(ical.PropUID, uid+"@busypeople")
		ev.Props.SetDateTime(ical.PropDateTimeStamp, w.now.UTC())
		ev.Props.SetText(ical.PropSummary, title)
		ev.Props.SetText(ical.PropTransparency, "TRANSPARENT")
		switch {
		case it.AllDay:
			ev.Props.SetDate(ical.PropDateTimeStart, it.Start.UTC())
			ev.Props.SetDate(ical.PropDateTimeEnd, it.End.UTC())
		case isMidnight(it.Start):
			ev.Props.SetDate(ical.PropDateTimeStart, it.Start.UTC())
			ev.Props.SetDate(ical.PropDateTimeEnd, it.Start.UTC().AddDate(0, 0, 1))
		default:
			ev.Props.SetDateTime(ical.PropDateTimeStart, it.Start.UTC())
		}
		w.cal.Children = append(w.cal.Children, ev.Component)
	}
	return nil
}

// nameAttendees names the organizers and attendees of events with
// attendees, in the workspace; nobody is named by their email.
func (i *Instance) nameAttendees(ctx context.Context, workspace types.IDV7, w *feedWriter, events []Event) {
	ws := types.NewNullIDV7FromIDV7(&workspace)
	nicknames := i.useNicknames(ctx, workspace)
	name := func(id types.IDV7) {
		if _, ok := w.names[id]; ok {
			return
		}
		w.names[id] = ""
		u, err := i.users.Get(ctx, id)
		if err != nil {
			return
		}
		if n, namesErr := u.GetNames(ctx, ws); namesErr == nil {
			w.names[id] = n.DisplayName("", nicknames)
		}
	}
	for _, e := range events {
		list := w.attendees[e.ID]
		if len(list) == 0 {
			continue
		}
		if e.CreatedBy != nil {
			name(*e.CreatedBy)
		}
		for _, a := range list {
			name(a.User)
		}
	}
}

// events writes events, series and their changed occurrences. A `masked`
// one is a busy slot ("Busy", no details), left out when free or
// cancelled. `invitee` is whose invitations they are: busy when they
// accepted or answered tentatively.
func (w *feedWriter) events(events []Event, masked func(Event) bool, invitee *types.IDV7) {
	overrides := map[types.IDV7][]Event{}
	for _, e := range events {
		if e.Parent != nil {
			overrides[*e.Parent] = append(overrides[*e.Parent], e)
		}
	}
	for _, series := range events {
		if series.Parent != nil {
			continue
		}
		hidden := func(e Event) bool {
			return masked(e) && (!e.Busy || e.Status == repository.CalendarEventStatusCancelled)
		}
		if hidden(series) {
			continue
		}
		changed := make([]Event, 0, len(overrides[series.ID]))
		for _, o := range overrides[series.ID] {
			if hidden(o) {
				series.ExDates = append(series.ExDates, *o.RecurrenceID)
				continue
			}
			changed = append(changed, o)
		}
		if series.Recurrence != "" && !masked(series) {
			changed = append(changed, w.answeredOccurrences(series, changed)...)
		}
		w.event(series, series, masked(series), invitee)
		for _, o := range changed {
			w.event(o, series, masked(o), invitee)
		}
	}
}

// answeredOccurrences are the occurrences of a series someone answered on
// their own, that are not changed: written as changed occurrences, so
// their answers show.
func (w *feedWriter) answeredOccurrences(series Event, changed []Event) []Event {
	var out []Event
	seen := map[int64]bool{}
	for _, o := range changed {
		seen[o.RecurrenceID.UnixNano()] = true
	}
	for _, d := range series.ExDates {
		seen[d.UnixNano()] = true
	}
	for _, a := range w.answers[series.ID] {
		at := a.Occurrence
		if seen[at.UnixNano()] {
			continue
		}
		seen[at.UnixNano()] = true
		o := series
		o.Parent, o.RecurrenceID = new(series.ID), new(at)
		o.Start, o.End = at, at.Add(series.End.Sub(series.Start))
		o.Recurrence, o.ExDates = "", nil
		out = append(out, o)
	}
	return out
}

// event writes an event, a series or one of its occurrences changed on
// its own.
func (w *feedWriter) event(e, series Event, masked bool, invitee *types.IDV7) {
	loc, err := time.LoadLocation(series.TimeZone)
	if err != nil {
		loc = time.UTC
	}
	ev := ical.NewEvent()
	p := ev.Props
	p.SetText(ical.PropUID, e.UID)
	p.SetDateTime(ical.PropDateTimeStamp, e.UpdatedAt.UTC())
	p.SetDateTime(ical.PropCreated, e.CreatedAt.UTC())
	p.SetDateTime(ical.PropLastModified, e.UpdatedAt.UTC())
	sequence := ical.NewProp(ical.PropSequence)
	sequence.Value = strconv.Itoa(int(e.Revision))
	p.Set(sequence)
	setTime(p, ical.PropDateTimeStart, e.Start, e.AllDay, loc, false)
	setTime(p, ical.PropDateTimeEnd, e.End, e.AllDay, loc, false)
	if e.RecurrenceID != nil {
		setTime(p, ical.PropRecurrenceID, *e.RecurrenceID, series.AllDay, loc, false)
	}
	if e.Recurrence != "" {
		rule := ical.NewProp(ical.PropRecurrenceRule)
		rule.Value = strings.TrimPrefix(strings.TrimSpace(e.Recurrence), "RRULE:")
		p.Set(rule)
		for _, d := range e.ExDates {
			setTime(p, ical.PropExceptionDates, d, e.AllDay, loc, true)
		}
	}
	p.SetText(ical.PropStatus, strings.ToUpper(string(e.Status)))
	busy := e.Busy
	if invitee != nil {
		answer := answerOf(*invitee, w.attendees[series.ID], w.answers[series.ID], e.RecurrenceID)
		busy = busy && (answer == repository.CalendarAnswerAccepted || answer == repository.CalendarAnswerTentative)
	}
	p.SetText(ical.PropTransparency, map[bool]string{true: "OPAQUE", false: "TRANSPARENT"}[busy])
	if masked {
		p.SetText(ical.PropClass, "PRIVATE")
		p.SetText(ical.PropSummary, w.loc.Get("Busy"))
		w.cal.Children = append(w.cal.Children, ev.Component)
		return
	}
	p.SetText(ical.PropClass, map[bool]string{true: "PRIVATE", false: "PUBLIC"}[e.Private])
	p.SetText(ical.PropSummary, e.Title)
	if e.Description != "" {
		p.SetText(ical.PropDescription, e.Description)
	}
	if e.Location != "" {
		p.SetText(ical.PropLocation, e.Location)
	}
	w.attendeesOf(p, e, series)
	w.cal.Children = append(w.cal.Children, ev.Component)
}

// attendeesOf writes the organizer and the attendees of an event, with
// their answers to it, as `urn:uuid:` addresses: emails are not shared.
func (w *feedWriter) attendeesOf(p ical.Props, e, series Event) {
	list := w.attendees[series.ID]
	if len(list) == 0 {
		return
	}
	address := func(name string, user types.IDV7) *ical.Prop {
		prop := ical.NewProp(name)
		prop.Value = "urn:uuid:" + user.String()
		if n := w.names[user]; n != "" {
			prop.Params.Set(ical.ParamCommonName, n)
		}
		return prop
	}
	if series.CreatedBy != nil {
		p.Set(address(ical.PropOrganizer, *series.CreatedBy))
	}
	for _, a := range list {
		prop := address(ical.PropAttendee, a.User)
		prop.Params.Set(ical.ParamRole, "REQ-PARTICIPANT")
		answer := answerOf(a.User, list, w.answers[series.ID], e.RecurrenceID)
		prop.Params.Set(ical.ParamParticipationStatus, strings.ToUpper(strings.ReplaceAll(string(answer), "_", "-")))
		p.Add(prop)
	}
}

// encode writes the document. One without events gets a UTC time zone, as
// a calendar needs a component.
func (w *feedWriter) encode() ([]byte, error) {
	if len(w.cal.Children) == 0 {
		standard := ical.NewComponent(ical.CompTimezoneStandard)
		standard.Props.SetDateTime(ical.PropDateTimeStart, time.Date(1970, 1, 1, 0, 0, 0, 0, time.UTC))
		standard.Props.Get(ical.PropDateTimeStart).Value = "19700101T000000"
		for _, name := range []string{ical.PropTimezoneOffsetFrom, ical.PropTimezoneOffsetTo} {
			offset := ical.NewProp(name)
			offset.Value = "+0000"
			standard.Props.Set(offset)
		}
		tz := ical.NewComponent(ical.CompTimezone)
		tz.Props.SetText(ical.PropTimezoneID, "UTC")
		tz.Children = append(tz.Children, standard)
		w.cal.Children = append(w.cal.Children, tz)
	}
	var buf bytes.Buffer
	if err := ical.NewEncoder(&buf).Encode(w.cal); err != nil {
		return nil, fmt.Errorf("failed to write a feed: %w", err)
	}
	return fold(buf.Bytes()), nil
}

// maxLineOctets is the longest line of a document, before it is folded.
const maxLineOctets = 75

// fold folds the lines of a document longer than [maxLineOctets], as RFC
// 5545 asks: a line break and a space, between characters.
func fold(doc []byte) []byte {
	lines := bytes.Split(doc, []byte("\r\n"))
	var out bytes.Buffer
	out.Grow(len(doc) + len(doc)/maxLineOctets*3)
	for k, line := range lines {
		if k > 0 {
			out.WriteString("\r\n")
		}
		limit := maxLineOctets
		for len(line) > limit {
			cut := limit
			for cut > 0 && !utf8.RuneStart(line[cut]) {
				cut--
			}
			out.Write(line[:cut])
			out.WriteString("\r\n ")
			line = line[cut:]
			limit = maxLineOctets - 1
		}
		out.Write(line)
	}
	return out.Bytes()
}

// setTime writes a time: a date for an all-day event, else a UTC time, or
// a local time with its time zone (its id, without VTIMEZONE: calendar
// apps know IANA zones). `add` adds a value (EXDATE) instead of setting
// it.
func setTime(p ical.Props, name string, t time.Time, allDay bool, loc *time.Location, add bool) {
	prop := ical.NewProp(name)
	switch {
	case allDay:
		prop.SetDate(t.UTC())
	case loc == time.UTC:
		prop.SetDateTime(t.UTC())
	default:
		prop.SetDateTime(t.In(loc))
	}
	if add {
		p.Add(prop)
		return
	}
	p.Set(prop)
}

// xText sets an extension text property, without the VALUE parameter its
// unknown type would add.
func xText(p ical.Props, name, value string) {
	p.SetText(name, value)
	p.Get(name).Params.Del(ical.ParamValue)
}
