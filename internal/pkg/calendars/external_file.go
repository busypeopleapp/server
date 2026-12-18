package calendars

import (
	"context"
	"fmt"
	"maps"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/i18n"
	"busypeople.tech/server/internal/pkg/mailing/mails"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

// externalFile writes the calendar files of a mail to people invited by
// email: the whole event or series as it is now, with its changed
// occurrences, so that a calendar app ends up with the same. Without its
// description nor who is invited, and with the link to its call of who
// reads it, if they may join it.
type externalFile struct {
	events []externalFileEvent
	// links are the links to the calls of each event or series, by address.
	links map[types.IDV7]map[string]string
	loc   i18n.Locale
}

// externalFileEvent is an event of a calendar file, with its series: itself
// unless it is a changed occurrence.
type externalFileEvent struct {
	event, series Event
}

// externalFile prepares the calendar files of a mail to people. A file
// replaces the event in their calendar app, so each has the links of who
// reads it again: new ones, as the former are not kept, but in
// `m.callTokens`.
func (i *Instance) externalFile(
	ctx context.Context,
	o *op,
	w workspaces.Workspace,
	l i18n.Locale,
	m externalMail,
	to []ExternalAttendee,
) (*externalFile, error) {
	f := &externalFile{links: map[types.IDV7]map[string]string{}, loc: l}
	if m.gone != nil {
		f.events = append(f.events, externalFileEvent{*m.gone, *m.gone})
	}
	for n, id := range m.series {
		events, err := i.withOverrides(ctx, o.q, m.about.Workspace, id)
		if err != nil {
			return nil, err
		}
		for _, e := range events {
			f.events = append(f.events, externalFileEvent{e, events[0]})
		}
		if !events[0].CallEnabled {
			continue
		}
		var known map[string]string
		if n == len(m.series)-1 {
			known = m.callTokens
		}
		if f.links[id], err = i.callLinks(ctx, o, w, l, events[0], known, to); err != nil {
			return nil, err
		}
	}
	return f, nil
}

// callLinks gives people their link to the calls of an event, by address,
// absolute: of the token `known` has, else a new one for those who may join
// them.
func (i *Instance) callLinks(
	ctx context.Context,
	o *op,
	w workspaces.Workspace,
	l i18n.Locale,
	e Event,
	known map[string]string,
	to []ExternalAttendee,
) (map[string]string, error) {
	tokens := make(map[string]string, len(to))
	var others []string
	for _, a := range to {
		if t := known[a.Email]; t != "" {
			tokens[a.Email] = t
		} else {
			others = append(others, a.Email)
		}
	}
	if len(others) > 0 {
		more, err := i.guests.LinkEventGuests(ctx, o.tx, e.Workspace, e.ID, others)
		if err != nil {
			return nil, fmt.Errorf("failed to give guests their link to a call: %w", err)
		}
		maps.Copy(tokens, more)
	}
	if len(tokens) == 0 {
		return nil, nil
	}
	base, err := w.URL(ctx)
	if err != nil {
		return nil, fmt.Errorf("failed to read the address of the workspace: %w", err)
	}
	for email, t := range tokens {
		tokens[email] = base + mails.GuestCallLink(l, t)
	}
	return tokens, nil
}

// of is the calendar file of who has this address.
func (f *externalFile) of(email string) (string, error) {
	w := newFeedWriter(i18n.DefaultLocale, time.Now())
	w.single()
	for _, e := range f.events {
		link, note := f.links[e.series.ID][email], ""
		if !e.event.CallEnabled || e.event.Status == repository.CalendarEventStatusCancelled {
			link = ""
		}
		if link != "" {
			note = mails.GuestCallNote(f.loc, link)
		}
		w.shared(e.event, e.series, link, note)
	}
	doc, err := w.encode()
	return string(doc), err
}
