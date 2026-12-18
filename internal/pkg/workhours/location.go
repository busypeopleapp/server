package workhours

import (
	"context"
	"fmt"
	"time"

	"busypeople.tech/server/pkg/types"
)

// Location is a member's time zone: `zone` (their profile's, an IANA
// name), else the workspace's ([WorkspaceTimeZone]), else UTC.
func (i *Instance) Location(ctx context.Context, workspace types.IDV7, zone *string) (*time.Location, error) {
	if zone != nil && *zone != "" {
		if loc, err := time.LoadLocation(*zone); err == nil {
			return loc, nil
		}
	}
	name, err := i.workspaceSettings.String(ctx, workspace, WorkspaceTimeZone)
	if err != nil {
		return nil, fmt.Errorf("failed to read the time zone: %w", err)
	}
	if loc, errLoad := time.LoadLocation(name); errLoad == nil && name != "" {
		return loc, nil
	}
	return time.UTC, nil
}

// Day is the start of the day of `t` in `loc`, and of the next day: a
// day lasts 23 or 25 hours across a change of time.
func Day(t time.Time, loc *time.Location) (time.Time, time.Time) {
	y, m, d := t.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, loc), time.Date(y, m, d+1, 0, 0, 0, 0, loc)
}

// Week is the start of the week of `t` in `loc`, the week starting on
// `first`, and of the next week.
func Week(t time.Time, loc *time.Location, first time.Weekday) (time.Time, time.Time) {
	start, _ := Day(t, loc)
	back := (int(start.Weekday()) - int(first) + 7) % 7
	y, m, d := start.Date()
	return time.Date(y, m, d-back, 0, 0, 0, 0, loc), time.Date(y, m, d-back+7, 0, 0, 0, 0, loc)
}
