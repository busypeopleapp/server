// Package workhours holds the working days and hours of workspaces, and
// refuses what their admins chose to refuse outside of them: calendar
// events, calls, writing in chats; but for the exempt members. See
// README.md.
package workhours

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"go.uber.org/fx"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/log"
	"busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/internal/pkg/workspacesettings"
	"busypeople.tech/server/pkg/types"
)

// Module is the fx module for the working hours.
var Module = fx.Module("workhours",
	fx.Provide(fx.Annotate(
		New,
		fx.From(new(*workspacesettings.Instance), new(*workspaces.Instance), new(*adminlogs.Instance)),
	)),
)

var (
	// ErrOutsideWorkHours is returned for what the workspace refuses
	// outside its working hours.
	ErrOutsideWorkHours = errors.New("outside working hours")
	// ErrInvalidExempt is returned for exempt members who are not active
	// members of the workspace.
	ErrInvalidExempt = errors.New("invalid exempt members")
)

// Feature is what a workspace may refuse outside working hours.
type Feature string

const (
	// Calendar is calendar events.
	Calendar Feature = "calendar"
	// Calls is starting and joining calls.
	Calls Feature = "calls"
	// Chat is writing in chats.
	Chat Feature = "chat"
)

// WorkHours are the working hours of a workspace and what it refuses
// outside of them.
type WorkHours struct {
	TimeZone string
	Schedule Schedule
	// Restricted tells, by feature, whether it is refused outside working
	// hours.
	Restricted map[Feature]bool
	// Exempt are the members the restrictions do not apply to.
	Exempt []types.IDV7
}

// Instance reads and enforces working hours.
type Instance struct {
	workspaceSettings WorkspaceSettings
	workspaces        Workspaces
	adminLogs         AdminLogs
	db                db.Handler
	store             cachestore.Storer
	logger            *zap.Logger
}

// New creates the working hours handler. Bridged (fx.From) params come
// first so the annotation maps them positionally.
func New(
	ws WorkspaceSettings,
	w Workspaces,
	a AdminLogs,
	handler db.Handler,
	store cachestore.Storer,
	logger *zap.Logger,
) *Instance {
	return &Instance{
		workspaceSettings: ws,
		workspaces:        w,
		adminLogs:         a,
		db:                handler,
		store:             store,
		logger:            log.ComponentLogger(logger, "workhours"),
	}
}

// Get returns the working hours of a workspace: the default schedule
// (Monday to Friday, 8:00 to 20:00) until its admins set one.
func (i *Instance) Get(ctx context.Context, workspace types.IDV7) (WorkHours, error) {
	stored, err := i.stored(ctx, workspace)
	if err != nil {
		return WorkHours{}, err
	}
	tz, err := i.workspaceSettings.String(ctx, workspace, WorkspaceTimeZone)
	if err != nil {
		return WorkHours{}, fmt.Errorf("failed to read the time zone: %w", err)
	}
	out := WorkHours{
		TimeZone:   tz,
		Schedule:   stored.Schedule,
		Exempt:     stored.Exempt,
		Restricted: map[Feature]bool{Calendar: false, Calls: false, Chat: false},
	}
	for feature, key := range restrictionKeys {
		if out.Restricted[feature], err = i.workspaceSettings.Bool(ctx, workspace, key); err != nil {
			return WorkHours{}, fmt.Errorf("failed to read a restriction: %w", err)
		}
	}
	return out, nil
}

// Set changes the schedule of a workspace and its exempt members (active
// members), by a workspace admin, recorded in the admin log. The time
// zone and the restrictions are workspace settings.
func (i *Instance) Set(
	ctx context.Context,
	workspace types.IDV7,
	schedule Schedule,
	exempt []types.IDV7,
	actor types.IDV7,
) (WorkHours, error) {
	if err := schedule.Validate(); err != nil {
		return WorkHours{}, err
	}
	exempt = slices.Compact(slices.SortedFunc(slices.Values(exempt), compareIDs))
	if exempt == nil {
		exempt = []types.IDV7{}
	}
	if len(exempt) > 0 {
		members, err := i.workspaces.ActiveMembersIn(ctx, workspace, exempt)
		if err != nil {
			return WorkHours{}, err
		}
		if len(members) != len(exempt) {
			return WorkHours{}, ErrInvalidExempt
		}
	}
	ownTx, txs, err := db.EnsureTx(ctx, i.db, nil)
	if err != nil {
		return WorkHours{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)
	q := i.db.Write().GetRepository().WithTx(txs[0])
	if err = writeSchedule(ctx, q, workspace, schedule, actor); err != nil {
		i.logger.Warn("failed to set working hours", zap.Error(err))
		return WorkHours{}, db.Error(err)
	}
	if err = q.ReplaceWorkHoursExempt(ctx, &repository.ReplaceWorkHoursExemptParams{
		Workspace: workspace, Users: exempt,
	}); err != nil {
		i.logger.Warn("failed to set the exempt members", zap.Error(err))
		return WorkHours{}, db.Error(err)
	}
	if _, err = i.adminLogs.Create(ctx, adminlogs.CreateParams{
		Admin: &actor, Action: repository.AdminLogActionUpdate, SubjectType: repository.AdminLogSubjectTypeWorkspace,
		SubjectID: workspace.String(), Metadata: map[string]string{"setting": "work_hours"},
	}, txs[0]); err != nil {
		return WorkHours{}, fmt.Errorf("failed to record the change: %w", err)
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return WorkHours{}, err
	}
	i.store.Delete(ctx, cacheKey(workspace))
	return i.Get(ctx, workspace)
}

// Check refuses, with [ErrOutsideWorkHours], a feature the workspace
// restricts, outside its working hours now, to a member not exempt.
func (i *Instance) Check(ctx context.Context, workspace, user types.IDV7, feature Feature) error {
	return i.check(ctx, workspace, user, feature, func(s Schedule, loc *time.Location) bool {
		return s.Contains(time.Now(), loc)
	})
}

// CheckEvent refuses, with [ErrOutsideWorkHours], a calendar event that is
// not within one working range of its day, when the workspace restricts
// calendar events and the member is not exempt. All-day events and events
// over several local days are always allowed.
func (i *Instance) CheckEvent(
	ctx context.Context,
	workspace, user types.IDV7,
	start, end time.Time,
	allDay bool,
) error {
	if allDay {
		return nil
	}
	return i.check(ctx, workspace, user, Calendar, func(s Schedule, loc *time.Location) bool {
		ly, lm, ld := start.In(loc).Date()
		last := end.In(loc)
		if end.After(start) {
			last = end.Add(-time.Nanosecond).In(loc)
		}
		if ey, em, ed := last.Date(); ey != ly || em != lm || ed != ld {
			return true
		}
		return s.Fits(start, end, loc)
	})
}

// cached is what the cache keeps of a workspace's working hours.
type cached struct {
	Schedule Schedule     `json:"schedule"`
	Exempt   []types.IDV7 `json:"exempt"`
}

// restrictionKeys are the settings restricting each feature.
var restrictionKeys = map[Feature]workspacesettings.Key{
	Calendar: WorkspaceRestrictCalendar,
	Calls:    WorkspaceRestrictCalls,
	Chat:     WorkspaceRestrictChat,
}

const cacheTTL = time.Minute

func cacheKey(workspace types.IDV7) string {
	return "work_hours:" + workspace.String()
}

// check applies a restriction: allowed when the feature is not restricted,
// the member exempt, or `allowed` says so for the schedule.
func (i *Instance) check(
	ctx context.Context,
	workspace, user types.IDV7,
	feature Feature,
	allowed func(Schedule, *time.Location) bool,
) error {
	restricted, err := i.workspaceSettings.Bool(ctx, workspace, restrictionKeys[feature])
	if err != nil {
		return fmt.Errorf("failed to read a restriction: %w", err)
	}
	if !restricted {
		return nil
	}
	stored, err := i.stored(ctx, workspace)
	if err != nil {
		return err
	}
	if slices.Contains(stored.Exempt, user) {
		return nil
	}
	tz, err := i.workspaceSettings.String(ctx, workspace, WorkspaceTimeZone)
	if err != nil {
		return fmt.Errorf("failed to read the time zone: %w", err)
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	if !allowed(stored.Schedule, loc) {
		RefusalsTotal.Inc(string(feature))
		return ErrOutsideWorkHours
	}
	return nil
}

// stored loads a workspace's schedule and exempt members, cached.
func (i *Instance) stored(ctx context.Context, workspace types.IDV7) (cached, error) {
	var out cached
	if err := i.store.Once(ctx, cacheKey(workspace), &out, cacheTTL, func(ctx context.Context) (any, error) {
		q := i.db.Read().GetRepository()
		c := cached{Schedule: DefaultSchedule()}
		set, err := q.HasWorkHours(ctx, workspace)
		if err != nil {
			return nil, err
		}
		if set {
			rows, rangesErr := q.SelectWorkHoursRanges(ctx, workspace)
			if rangesErr != nil {
				return nil, rangesErr
			}
			c.Schedule = scheduleFromDB(rows)
		}
		if c.Exempt, err = q.SelectWorkHoursExempt(ctx, workspace); err != nil {
			return nil, err
		}
		return c, nil
	}); err != nil {
		i.logger.Warn("failed to load working hours", zap.Error(err))
		return cached{}, db.Error(err)
	}
	return out, nil
}

// writeSchedule makes a schedule the workspace's: its marker, and a row per
// working range.
func writeSchedule(
	ctx context.Context,
	q repository.Querier,
	workspace types.IDV7,
	schedule Schedule,
	actor types.IDV7,
) error {
	if err := q.UpsertWorkHours(ctx, &repository.UpsertWorkHoursParams{
		Workspace: workspace, UpdatedBy: types.NewNullIDV7FromIDV7(&actor),
	}); err != nil {
		return err
	}
	if err := q.DeleteWorkHoursRanges(ctx, workspace); err != nil {
		return err
	}
	for day, ranges := range schedule {
		for _, r := range ranges {
			if err := q.InsertWorkHoursRange(ctx, &repository.InsertWorkHoursRangeParams{
				Workspace: workspace, Day: isoDay(time.Weekday(day)),
				StartsAt: db.FromClock(time.Duration(r.Start) * time.Minute),
				EndsAt:   db.FromClock(time.Duration(r.End) * time.Minute),
			}); err != nil {
				return err
			}
		}
	}
	return nil
}

// scheduleFromDB builds a schedule from its rows, ordered by day and
// start.
func scheduleFromDB(rows []*repository.WorkspacesWorkHoursRange) Schedule {
	var s Schedule
	for _, r := range rows {
		day := time.Weekday(r.Day % 7)
		s[day] = append(s[day], Range{
			Start: int(db.ToClock(r.StartsAt) / time.Minute), End: int(db.ToClock(r.EndsAt) / time.Minute),
		})
	}
	return s
}

// isoDay is a week day as ISO numbers it: 1 for Monday to 7 for Sunday.
func isoDay(d time.Weekday) int16 {
	if d == time.Sunday {
		return 7
	}
	return int16(d)
}

func compareIDs(a, b types.IDV7) int {
	switch as, bs := a.String(), b.String(); {
	case as < bs:
		return -1
	case as > bs:
		return 1
	}
	return 0
}
