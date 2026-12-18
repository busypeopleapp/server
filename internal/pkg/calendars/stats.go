package calendars

import (
	"context"
	"errors"
	"math"
	"slices"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// Period is the length of a stats period.
type Period string

const (
	// PeriodWeek is 7 days from its start.
	PeriodWeek Period = "week"
	// PeriodMonth is a calendar month, from its 1st.
	PeriodMonth Period = "month"
	// PeriodYear is a calendar year, from 1 January.
	PeriodYear Period = "year"
)

// maxStatsOccurrences bounds the occurrences a period's stats count.
const maxStatsOccurrences = 50_000

var (
	// ErrInvalidPeriod is returned for an unknown period, or a month or year
	// that does not start on its first day.
	ErrInvalidPeriod = errors.New("invalid period")
	// ErrInvalidTimeZone is returned for an unknown time zone.
	ErrInvalidTimeZone = errors.New("invalid time zone")
)

// PeriodStats are the figures of a period of the actor's calendars.
type PeriodStats struct {
	// Buckets are the hours in events of each local day (week, month) or
	// month (year).
	Buckets []float64
	// Events is the number of occurrences in the period.
	Events int
	// Hours is the time taken by busy timed events in the period.
	Hours float64
}

// Stats counts a period of the actor's own personal calendars, and of the
// invitations they accepted or answered tentatively: the occurrences
// overlapping it (cancelled ones left out), and the time busy timed ones
// take, overlaps counted once, clipped to the period, by local day (or
// month for a year). `start` is the period's first local day (its date
// only is read), cut in `timeZone`; figures are rounded to one decimal.
func (i *Instance) Stats(
	ctx context.Context,
	workspace types.IDV7,
	period Period,
	start time.Time,
	timeZone string,
	actor Actor,
) (PeriodStats, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return PeriodStats{}, err
	}
	loc, err := time.LoadLocation(timeZone)
	if err != nil || timeZone == "" {
		return PeriodStats{}, ErrInvalidTimeZone
	}
	bounds, err := periodBounds(period, start, loc)
	if err != nil {
		return PeriodStats{}, err
	}
	from, to := bounds[0], bounds[len(bounds)-1]
	occurrences, err := i.ownOccurrences(ctx, workspace, from, to, actor, attending)
	if err != nil {
		return PeriodStats{}, err
	}
	return periodStats(occurrences, bounds, dayRange(bounds, loc)), nil
}

// ownOccurrences are the occurrences in [from, to) of the actor's personal
// calendars, and of the invitations whose answer `keep` keeps.
func (i *Instance) ownOccurrences(
	ctx context.Context,
	workspace types.IDV7,
	from, to time.Time,
	actor Actor,
	keep func(repository.CalendarAnswer) bool,
) ([]Occurrence, error) {
	q := i.db.Read().GetRepository()
	rows, err := q.SelectOwnerEventsInRange(ctx, &repository.SelectOwnerEventsInRangeParams{
		Workspace: workspace, Owner: actor.User, RangeFrom: from.Add(-allDaySlack), RangeTo: to.Add(allDaySlack),
		MaxRows: maxRangeRows,
	})
	if err != nil {
		return nil, i.dbErr("list a member's events", err)
	}
	parents := make([]types.IDV7, 0, len(rows))
	for _, r := range rows {
		if r.Rrule.Valid {
			parents = append(parents, r.ID)
		}
	}
	overrides, err := q.SelectOwnerEventOverrides(ctx, &repository.SelectOwnerEventOverridesParams{
		Workspace: workspace, Owner: actor.User, Parents: parents, RangeFrom: from.Add(-allDaySlack),
		RangeTo: to.Add(allDaySlack),
	})
	if err != nil {
		return nil, i.dbErr("list a member's changed occurrences", err)
	}
	events := make([]Event, 0, len(rows)+len(overrides))
	for _, r := range append(rows, overrides...) {
		events = append(events, eventFromDB(r))
	}
	occurrences, err := Occurrences(events, from, to, maxStatsOccurrences)
	if err != nil {
		return nil, err
	}
	calendars, err := q.SelectOwnerCalendars(ctx, &repository.SelectOwnerCalendarsParams{
		Workspace: workspace, Owner: actor.User,
	})
	if err != nil {
		return nil, i.dbErr("list a member's calendars", err)
	}
	for _, c := range calendars {
		if !c.IsDefault {
			continue
		}
		invitations, invErr := i.invitations(ctx, q, calendarFor(c, actor), from, to, actor.User)
		if invErr != nil {
			return nil, invErr
		}
		for _, o := range invitations {
			if keep(o.Answer) {
				occurrences = append(occurrences, o)
			}
		}
	}
	return occurrences, nil
}

// attending keeps the invitations accepted or answered tentatively.
func attending(a repository.CalendarAnswer) bool {
	return a == repository.CalendarAnswerAccepted || a == repository.CalendarAnswerTentative
}

// periodBounds are the local midnights cutting a period into its buckets:
// days for a week or month, months for a year; the first is its start,
// the last its end.
func periodBounds(period Period, start time.Time, loc *time.Location) ([]time.Time, error) {
	y, m, d := start.Date()
	var n int
	next := func(k int) time.Time { return time.Date(y, m, d+k, 0, 0, 0, 0, loc) }
	switch period {
	case PeriodWeek:
		n = 7
	case PeriodMonth:
		if d != 1 {
			return nil, ErrInvalidPeriod
		}
		n = time.Date(y, m+1, 0, 0, 0, 0, 0, time.UTC).Day()
	case PeriodYear:
		if d != 1 || m != time.January {
			return nil, ErrInvalidPeriod
		}
		n = 12
		next = func(k int) time.Time { return time.Date(y, m+time.Month(k), 1, 0, 0, 0, 0, loc) }
	default:
		return nil, ErrInvalidPeriod
	}
	bounds := make([]time.Time, n+1)
	for k := range bounds {
		bounds[k] = next(k)
	}
	return bounds, nil
}

// dayRange is the period's local dates, as the UTC midnights all-day
// events are kept at: [first, end).
func dayRange(bounds []time.Time, loc *time.Location) [2]time.Time {
	date := func(t time.Time) time.Time {
		y, m, d := t.In(loc).Date()
		return time.Date(y, m, d, 0, 0, 0, 0, time.UTC)
	}
	return [2]time.Time{date(bounds[0]), date(bounds[len(bounds)-1])}
}

// periodStats counts occurrences in a period cut by `bounds`: all of them
// in events (all-day ones by their dates, within `days`), and the busy
// timed ones' merged time in hours and buckets.
func periodStats(occurrences []Occurrence, bounds []time.Time, days [2]time.Time) PeriodStats {
	from, to := bounds[0], bounds[len(bounds)-1]
	out := PeriodStats{Buckets: make([]float64, len(bounds)-1)}
	var busy [][2]time.Time
	for _, o := range occurrences {
		if o.Status == repository.CalendarEventStatusCancelled {
			continue
		}
		if o.AllDay {
			if o.Start.Before(days[1]) && o.End.After(days[0]) {
				out.Events++
			}
			continue
		}
		if !overlaps(o.Start, o.End, false, from, to) {
			continue
		}
		out.Events++
		if o.Busy && o.End.After(o.Start) {
			busy = append(busy, [2]time.Time{maxTime(o.Start, from), minTime(o.End, to)})
		}
	}
	var total time.Duration
	for _, span := range merge(busy) {
		total += span[1].Sub(span[0])
		spread(out.Buckets, bounds, span)
	}
	for k := range out.Buckets {
		out.Buckets[k] = oneDecimal(out.Buckets[k])
	}
	out.Hours = oneDecimal(total.Hours())
	return out
}

// spread adds a span's hours to the buckets it falls in.
func spread(buckets []float64, bounds []time.Time, span [2]time.Time) {
	for k := range buckets {
		if s, e := maxTime(span[0], bounds[k]), minTime(span[1], bounds[k+1]); e.After(s) {
			buckets[k] += e.Sub(s).Hours()
		}
	}
}

// merge joins overlapping spans, by start.
func merge(spans [][2]time.Time) [][2]time.Time {
	slices.SortFunc(spans, func(a, b [2]time.Time) int { return a[0].Compare(b[0]) })
	var out [][2]time.Time
	for _, s := range spans {
		if n := len(out); n > 0 && !s[0].After(out[n-1][1]) {
			out[n-1][1] = maxTime(out[n-1][1], s[1])
			continue
		}
		out = append(out, s)
	}
	return out
}

func oneDecimal(v float64) float64 {
	return math.Round(v*10) / 10
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
