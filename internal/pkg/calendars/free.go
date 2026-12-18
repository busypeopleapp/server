package calendars

import (
	"context"
	"errors"
	"fmt"
	"time"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/workhours"
	"busypeople.tech/server/pkg/types"
)

const (
	// DefaultFreeSlotMinutes is the default of the workspace setting
	// [WorkspaceFreeSlotMinutes].
	DefaultFreeSlotMinutes = 30
	// MaxFreeSlotMinutes is the longest free slot searched, a day.
	MaxFreeSlotMinutes = 1440
	// FreeSlotStepMinutes is what free slot lengths are multiples of.
	FreeSlotStepMinutes = 5
	// FreeSlotSearchDays is how far a free slot is looked for.
	FreeSlotSearchDays = 30
	// FreeSlotAlign is what free slots start on: a quarter of an hour.
	FreeSlotAlign = 15 * time.Minute
)

var (
	// ErrNoSuchMember is returned for a user who is not an active member
	// of the workspace.
	ErrNoSuchMember = errors.New("no such member")
	// ErrInvalidDuration is returned for a free slot length out of 5 to
	// 1440 minutes, or not a multiple of 5.
	ErrInvalidDuration = errors.New("invalid duration")
	// ErrInvalidFrom is returned for a free slot search starting more than
	// [MaxRange] away from now.
	ErrInvalidFrom = errors.New("invalid search start")
)

// FreeSlot is the first common free slot found by [Instance.NextFree].
type FreeSlot struct {
	// Start and End are the slot, in UTC; nil when none fits before
	// SearchedUntil.
	Start *time.Time
	End   *time.Time
	// Minutes is the length searched.
	Minutes int
	// SearchedUntil is the end of the search.
	SearchedUntil time.Time
}

// NextFree finds the first slot of `minutes` (nil: the workspace's
// [WorkspaceFreeSlotMinutes]) when both a member and the actor are free,
// from `from` (nil: now) rounded up to [FreeSlotAlign], within
// [FreeSlotSearchDays]. Each is taken by every event of their personal
// calendars, free ones included, and every invitation they did not
// decline (unanswered ones included), series expanded, cancelled ones left
// out; an all-day event takes its whole days in its owner's time zone (the workspace's
// when they have none). The slot lies within one working range of the
// workspace's schedule, read in its time zone; with no range at all, any
// time is. Slots start on a quarter of an hour. Only the slot is returned,
// never the events: any member may look for one with any member, the
// actor alone when they are the member.
func (i *Instance) NextFree(
	ctx context.Context,
	workspace, member types.IDV7,
	minutes *int,
	from *time.Time,
	actor Actor,
) (FreeSlot, error) {
	if err := i.requireEnabled(ctx, workspace); err != nil {
		return FreeSlot{}, err
	}
	length, err := i.freeSlotMinutes(ctx, workspace, minutes)
	if err != nil {
		return FreeSlot{}, err
	}
	now := time.Now()
	start := now
	if from != nil {
		if from.Before(now.Add(-MaxRange)) || from.After(now.Add(MaxRange)) {
			return FreeSlot{}, ErrInvalidFrom
		}
		start = *from
	}
	start = alignUp(start.UTC())
	until := start.AddDate(0, 0, FreeSlotSearchDays)

	active, err := i.workspaces.IsMember(ctx, workspace, member)
	if err != nil {
		return FreeSlot{}, fmt.Errorf("failed to check the member: %w", err)
	}
	if !active {
		return FreeSlot{}, ErrNoSuchMember
	}
	hours, err := i.workHours.Get(ctx, workspace)
	if err != nil {
		return FreeSlot{}, fmt.Errorf("failed to read the working hours: %w", err)
	}
	workLoc := loadLocation(hours.TimeZone, time.UTC)
	busy, err := i.busyOf(ctx, workspace, member, start, until, workLoc)
	if err != nil {
		return FreeSlot{}, err
	}
	if actor.User != member {
		mine, errMine := i.busyOf(ctx, workspace, actor.User, start, until, workLoc)
		if errMine != nil {
			return FreeSlot{}, errMine
		}
		busy = merge(append(busy, mine...))
	}
	out := FreeSlot{Minutes: length, SearchedUntil: until}
	duration := time.Duration(length) * time.Minute
	if at, ok := firstFree(
		busy,
		workWindows(hours.Schedule, workLoc, start, until),
		start, until, duration,
	); ok {
		at = at.UTC()
		end := at.Add(duration)
		out.Start, out.End = &at, &end
	}
	return out, nil
}

// busyOf are the times a member is busy around [from, to), merged: their
// all-day events in their time zone, or `fallback` when they have none.
func (i *Instance) busyOf(
	ctx context.Context,
	workspace, user types.IDV7,
	from, to time.Time,
	fallback *time.Location,
) ([][2]time.Time, error) {
	u, err := i.users.Get(ctx, user)
	if err != nil {
		return nil, fmt.Errorf("failed to read the member: %w", err)
	}
	loc := fallback
	if tz := u.TimeZone(); tz != nil {
		loc = loadLocation(*tz, fallback)
	}
	// A day around the search catches all-day events of every time zone.
	occurrences, err := i.ownOccurrences(ctx, workspace, from.Add(-allDaySlack), to.Add(allDaySlack),
		Actor{User: user}, notDeclined)
	if err != nil {
		return nil, err
	}
	return busySpans(occurrences, loc), nil
}

// freeSlotMinutes is the length asked for, checked, or the workspace's.
func (i *Instance) freeSlotMinutes(ctx context.Context, workspace types.IDV7, minutes *int) (int, error) {
	if minutes == nil {
		v, err := i.workspaceSettings.Int(ctx, workspace, WorkspaceFreeSlotMinutes)
		if err != nil {
			return 0, fmt.Errorf("failed to read the free slot length: %w", err)
		}
		return int(v), nil
	}
	if *minutes < FreeSlotStepMinutes || *minutes > MaxFreeSlotMinutes || *minutes%FreeSlotStepMinutes != 0 {
		return 0, ErrInvalidDuration
	}
	return *minutes, nil
}

// busySpans are the times the occurrences take, merged, by start: all
// but cancelled ones, free ones included, an all-day one from the local midnight of its
// first day to that of the day after its last, in `loc`.
func busySpans(occurrences []Occurrence, loc *time.Location) [][2]time.Time {
	spans := make([][2]time.Time, 0, len(occurrences))
	for _, o := range occurrences {
		if o.Status == repository.CalendarEventStatusCancelled {
			continue
		}
		if o.AllDay {
			end := o.End
			if !end.After(o.Start) {
				end = o.Start.AddDate(0, 0, 1)
			}
			spans = append(spans, [2]time.Time{localMidnight(o.Start, loc), localMidnight(end, loc)})
			continue
		}
		if o.End.After(o.Start) {
			spans = append(spans, [2]time.Time{o.Start, o.End})
		}
	}
	return merge(spans)
}

// workWindows are the working ranges of `schedule` in `loc` overlapping
// [from, to), by start; the whole of it when the schedule has no range.
func workWindows(schedule workhours.Schedule, loc *time.Location, from, to time.Time) [][2]time.Time {
	worked := false
	for _, day := range schedule {
		worked = worked || len(day) > 0
	}
	if !worked {
		return [][2]time.Time{{from, to}}
	}
	var out [][2]time.Time
	y, m, d := from.In(loc).Date()
	for day := time.Date(y, m, d-1, 0, 0, 0, 0, loc); day.Before(to); {
		next := time.Date(day.Year(), day.Month(), day.Day()+1, 0, 0, 0, 0, loc)
		for _, r := range schedule[day.Weekday()] {
			start := time.Date(day.Year(), day.Month(), day.Day(), r.Start/60, r.Start%60, 0, 0, loc)
			end := next
			if r.End < 24*60 {
				end = time.Date(day.Year(), day.Month(), day.Day(), r.End/60, r.End%60, 0, 0, loc)
			}
			if end.After(from) && start.Before(to) {
				out = append(out, [2]time.Time{start, end})
			}
		}
		day = next
	}
	return out
}

// firstFree is the first start, on [FreeSlotAlign], of a slot of `duration`
// within [from, to) and one window that overlaps no busy span.
func firstFree(busy, windows [][2]time.Time, from, to time.Time, duration time.Duration) (time.Time, bool) {
	k := 0
	for _, w := range windows {
		end := minTime(w[1], to)
		for at := alignUp(maxTime(w[0], from)); !at.Add(duration).After(end); {
			for k < len(busy) && !busy[k][1].After(at) {
				k++
			}
			if k == len(busy) || !busy[k][0].Before(at.Add(duration)) {
				return at, true
			}
			at = alignUp(busy[k][1])
		}
	}
	return time.Time{}, false
}

// notDeclined keeps the invitations not declined: unanswered ones too.
func notDeclined(a repository.CalendarAnswer) bool {
	return a != repository.CalendarAnswerDeclined
}

// alignUp rounds a moment up to [FreeSlotAlign].
func alignUp(t time.Time) time.Time {
	if r := t.Truncate(FreeSlotAlign); !r.Equal(t) {
		return r.Add(FreeSlotAlign)
	}
	return t
}

// localMidnight is the midnight in `loc` of the date of an all-day
// event's bound, kept at UTC midnight.
func localMidnight(date time.Time, loc *time.Location) time.Time {
	y, m, d := date.UTC().Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc)
}

// loadLocation is the time zone named, or `fallback` for an unknown or
// empty one.
func loadLocation(name string, fallback *time.Location) *time.Location {
	if name == "" {
		return fallback
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return fallback
	}
	return loc
}
