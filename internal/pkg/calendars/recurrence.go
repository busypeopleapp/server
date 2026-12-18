package calendars

import (
	"slices"
	"strings"
	"time"

	"github.com/teambition/rrule-go"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Bounds of repeating events.
const (
	// MaxRange is the longest date range read at once.
	MaxRange = 366 * 24 * time.Hour
	// MaxOccurrences is the most occurrences a read returns.
	MaxOccurrences = 5000
	// MaxRecurrenceLength bounds a repeat rule, in bytes.
	MaxRecurrenceLength = 1000
	// maxSeriesScan is how many occurrences a series is followed to find
	// its end; one going on longer is read as endless.
	maxSeriesScan = 100_000
	// allDaySlack widens the range of all-day events, kept as dates at
	// UTC midnight: a reader's day starts up to 14 h before or after.
	allDaySlack = 14 * time.Hour
)

// Occurrence is an event, or one occurrence of a series, in a date range.
// Its times are in UTC, whatever time zone its series repeats in.
type Occurrence struct {
	// Event is the event: the series, or the occurrence changed on its
	// own.
	Event types.IDV7
	// Series and RecurrenceID tell which occurrence of a series this is:
	// the series, and the occurrence's original start.
	Series       *types.IDV7
	RecurrenceID *time.Time
	Start        time.Time
	End          time.Time
	AllDay       bool
	Busy         bool
	Status       repository.CalendarEventStatus
	// Details are what the event says; nil when the reader sees only a
	// busy slot (a private calendar, or a private event).
	Details *Event
	// Calendar is the event's own calendar.
	Calendar types.IDV7
	// Invitation tells an event the calendar's owner is invited to, from
	// another calendar, and Answer their answer to this occurrence.
	Invitation bool
	Answer     repository.CalendarAnswer
}

// Occurrences returns the occurrences of `events` (single events, series
// and the occurrences changed on their own) overlapping [from, to), by
// start, at most `limit`. A changed occurrence replaces its series' one,
// and skipped ones (ExDates) are left out.
func Occurrences(events []Event, from, to time.Time, limit int) ([]Occurrence, error) {
	overridden := changedOccurrences(events)
	var out []Occurrence
	for idx := range events {
		e := &events[idx]
		if e.Parent != nil {
			if overlaps(e.Start, e.End, e.AllDay, from, to) {
				out = append(out, occurrence(e, e.Start, e.RecurrenceID, e.Parent))
			}
			continue
		}
		if e.Recurrence == "" {
			if overlaps(e.Start, e.End, e.AllDay, from, to) {
				out = append(out, occurrence(e, e.Start, nil, nil))
			}
			continue
		}
		series, err := seriesOccurrences(e, from, to, overridden[e.ID], limit)
		if err != nil {
			return nil, err
		}
		if out = append(out, series...); len(out) > 2*limit {
			out = earliest(out, limit)
		}
	}
	return earliest(out, limit), nil
}

// ParseRecurrence reads a repeat rule (an RFC 5545 RRULE value, with or
// without its "RRULE:" name) for a series starting at `start`, expanded
// in its time zone. It refuses rules repeating more often than hourly.
func ParseRecurrence(rule string, start time.Time, timeZone string) (*rrule.RRule, error) {
	rule = strings.TrimPrefix(strings.TrimSpace(rule), "RRULE:")
	if rule == "" || len(rule) > MaxRecurrenceLength || strings.ContainsAny(rule, "\r\n") {
		return nil, ErrInvalidRecurrence
	}
	loc, err := time.LoadLocation(timeZone)
	if err != nil {
		return nil, ErrInvalidEvent
	}
	opt, err := rrule.StrToROptionInLocation(rule, loc)
	if err != nil || opt.Freq > rrule.HOURLY {
		return nil, ErrInvalidRecurrence
	}
	opt.Dtstart = start.In(loc)
	r, err := rrule.NewRRule(*opt)
	if err != nil {
		return nil, ErrInvalidRecurrence
	}
	return r, nil
}

// seriesOccurrences are the occurrences of a series overlapping [from,
// to), but the skipped and changed ones, at most `limit` (plus one).
func seriesOccurrences(e *Event, from, to time.Time, changed map[int64]bool, limit int) ([]Occurrence, error) {
	rule, err := ParseRecurrence(e.Recurrence, e.Start, e.TimeZone)
	if err != nil {
		return nil, err
	}
	duration := e.End.Sub(e.Start)
	after, before := from.Add(-duration), to
	if e.AllDay {
		after, before = after.Add(-allDaySlack), before.Add(allDaySlack)
	}
	var out []Occurrence
	for _, start := range rule.Between(after, before, true) {
		if !overlaps(start, start.Add(duration), e.AllDay, from, to) ||
			changed[start.Unix()] || slices.ContainsFunc(e.ExDates, start.Equal) {
			continue
		}
		out = append(out, occurrence(e, start, new(start), new(e.ID)))
		if len(out) > limit {
			break
		}
	}
	return out, nil
}

// seriesEnd is when the last occurrence of a series ends; nil when it
// goes on without end (or longer than [maxSeriesScan] occurrences).
func seriesEnd(rule *rrule.RRule, duration time.Duration) *time.Time {
	if rule.OrigOptions.Count == 0 && rule.OrigOptions.Until.IsZero() {
		return nil
	}
	next := rule.Iterator()
	var last time.Time
	found := false
	for range maxSeriesScan {
		t, ok := next()
		if !ok {
			if !found {
				return nil
			}
			return new(last.Add(duration))
		}
		last, found = t, true
	}
	return nil
}

// isOccurrence tells whether a series has an occurrence starting at `at`.
func isOccurrence(rule *rrule.RRule, at time.Time) bool {
	return slices.ContainsFunc(rule.Between(at, at, true), at.Equal)
}

// cutRule is a series' rule ending before `at`: its first occurrences, by
// count or until then; and the rule of the series going on from `at`.
// Returns empty rules when `at` is the first occurrence (nothing before).
func cutRule(rule *rrule.RRule, at time.Time) (string, string) {
	start := rule.OrigOptions.Dtstart
	n := len(rule.Between(start, at.Add(-time.Second), true))
	if n == 0 {
		return "", ""
	}
	head, tail := rule.OrigOptions, rule.OrigOptions
	head.Dtstart, tail.Dtstart = time.Time{}, time.Time{}
	if head.Count > 0 {
		head.Count = n
		tail.Count = rule.OrigOptions.Count - n
	} else {
		head.Until = at.Add(-time.Second).UTC()
	}
	return head.RRuleString(), tail.RRuleString()
}

// overlaps tells whether [start, end) overlaps [from, to); an event of no
// length overlaps when it falls in the range. All-day events, kept at UTC
// midnight, overlap a range widened by [allDaySlack].
func overlaps(start, end time.Time, allDay bool, from, to time.Time) bool {
	if allDay {
		from, to = from.Add(-allDaySlack), to.Add(allDaySlack)
	}
	if end.Equal(start) {
		return !start.Before(from) && start.Before(to)
	}
	return start.Before(to) && end.After(from)
}

// changedOccurrences are the original starts (Unix seconds) of the
// occurrences changed on their own, by series.
func changedOccurrences(events []Event) map[types.IDV7]map[int64]bool {
	out := map[types.IDV7]map[int64]bool{}
	for _, e := range events {
		if e.Parent != nil && e.RecurrenceID != nil {
			if out[*e.Parent] == nil {
				out[*e.Parent] = map[int64]bool{}
			}
			out[*e.Parent][e.RecurrenceID.Unix()] = true
		}
	}
	return out
}

// earliest sorts occurrences by start and keeps the first `limit`.
func earliest(out []Occurrence, limit int) []Occurrence {
	slices.SortStableFunc(out, func(a, b Occurrence) int { return a.Start.Compare(b.Start) })
	if len(out) > limit {
		out = out[:limit]
	}
	return out
}

// occurrence is an event's occurrence starting at `start`, its times in UTC:
// a series is expanded in its own time zone.
func occurrence(e *Event, start time.Time, recurrenceID *time.Time, series *types.IDV7) Occurrence {
	start = start.UTC()
	if recurrenceID != nil {
		recurrenceID = new(recurrenceID.UTC())
	}
	return Occurrence{
		Event:        e.ID,
		Series:       series,
		RecurrenceID: recurrenceID,
		Start:        start,
		End:          start.Add(e.End.Sub(e.Start)),
		AllDay:       e.AllDay,
		Busy:         e.Busy,
		Status:       e.Status,
		Details:      e,
		Calendar:     e.Calendar,
	}
}
