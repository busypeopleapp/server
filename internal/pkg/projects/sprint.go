package projects

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrSprintsDisabled is returned when using sprints (closing one,
	// planning a task or filtering a board) of a project that has them
	// turned off. Disabled sprints are hidden, not deleted.
	ErrSprintsDisabled = errors.New("sprints are disabled for this project")
	// ErrInvalidSprintSettings is returned when sprints are enabled
	// without a start day, a length (1–365 days) and a begin date falling
	// on the start day.
	ErrInvalidSprintSettings = errors.New("invalid sprint settings")
	// ErrInvalidSprint is returned for a sprint number below 1.
	ErrInvalidSprint = errors.New("invalid sprint number")
	// ErrClosedSprint is returned when planning a task in a sprint that
	// is already closed.
	ErrClosedSprint = errors.New("sprint is closed")
	// ErrSprintOnSubTask is returned when a sprint is set on a sub-task:
	// only top-level tasks are planned in sprints.
	ErrSprintOnSubTask = errors.New("sub-tasks cannot be planned in a sprint")
	// ErrSprintAlreadyClosed is returned when a concurrent close already
	// moved the project to the next sprint.
	ErrSprintAlreadyClosed = errors.New("sprint was already closed")
)

const (
	// MaxSprintLengthDays is the longest allowed sprint.
	MaxSprintLengthDays = 365
	// activityDetailSprint is the activity detail recorded when a task's
	// sprint changes.
	activityDetailSprint = "sprint"
)

// SprintSettings are the sprint settings of a project. Sprints are not
// stored: sprint n starts on BeginDate + (n-1) × LengthDays and lasts
// LengthDays days; sprints before Current are closed. While Enabled,
// StartDay, LengthDays and BeginDate are set and BeginDate falls on
// StartDay.
type SprintSettings struct {
	Enabled    bool
	StartDay   *time.Weekday
	LengthDays *int32
	// BeginDate is the first day of sprint 1 (a date, at UTC midnight).
	BeginDate *time.Time
	// Current is the number of the current sprint, from 1.
	Current int32
}

// Sprint is the computed information of one sprint.
type Sprint struct {
	Number int32
	// StartDate and EndDate are the first and last days of the sprint
	// (dates, at UTC midnight); EndDate is inclusive.
	StartDate time.Time
	EndDate   time.Time
	Closed    bool
	Current   bool
	// TasksCount is the number of tasks planned in the sprint, and
	// DoneTasksCount those of them completed or archived.
	TasksCount     int64
	DoneTasksCount int64
}

// ListSprintsParams pages the sprints of a project: sprints 1 to the
// current one, plus Upcoming later ones.
type ListSprintsParams struct {
	Upcoming int32
	Limit    int32
	Offset   int32
}

// SprintSettingsParams sets sprint settings on project creation or
// update. A nil field means "unset" on creation and "no change" on
// update; the merged settings are validated (see [SprintSettings]).
type SprintSettingsParams struct {
	Enabled    *bool
	StartDay   *time.Weekday
	LengthDays *int32
	BeginDate  *time.Time
}

// Sprint returns the information of sprint `number`. The settings must
// be complete (sprints enabled).
func (s SprintSettings) Sprint(number int32) Sprint {
	start := s.BeginDate.AddDate(0, 0, int((number-1)*(*s.LengthDays)))
	return Sprint{
		Number:    number,
		StartDate: start,
		EndDate:   start.AddDate(0, 0, int(*s.LengthDays)-1),
		Closed:    number < s.Current,
		Current:   number == s.Current,
	}
}

// Validate checks the settings: when enabled, the start day, the length
// (1–[MaxSprintLengthDays] days) and a begin date falling on the start
// day are required.
func (s SprintSettings) Validate() error {
	if !s.Enabled {
		return nil
	}
	if s.StartDay == nil || s.LengthDays == nil || s.BeginDate == nil {
		return ErrInvalidSprintSettings
	}
	if *s.LengthDays < 1 || *s.LengthDays > MaxSprintLengthDays || s.BeginDate.Weekday() != *s.StartDay {
		return ErrInvalidSprintSettings
	}
	return nil
}

// Merge returns the settings with `params` applied over them.
func (s SprintSettings) Merge(params SprintSettingsParams) SprintSettings {
	if params.Enabled != nil {
		s.Enabled = *params.Enabled
	}
	if params.StartDay != nil {
		s.StartDay = params.StartDay
	}
	if params.LengthDays != nil {
		s.LengthDays = params.LengthDays
	}
	if params.BeginDate != nil {
		date := toDate(*params.BeginDate)
		s.BeginDate = &date
	}
	return s
}

// GetSprint returns sprint `number` of a project.
func (i *Instance) GetSprint(ctx context.Context, project types.IDV7, number int32, tx ...pgx.Tx) (Sprint, error) {
	settings, err := i.sprintSettings(ctx, project, tx...)
	if err != nil {
		return Sprint{}, err
	}
	if number < 1 {
		return Sprint{}, ErrInvalidSprint
	}
	sprints := []Sprint{settings.Sprint(number)}
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	if err = i.countSprintTasks(ctx, q, project, sprints); err != nil {
		return Sprint{}, err
	}
	return sprints[0], nil
}

// ListSprints returns a page of the sprints of a project, oldest first:
// every sprint up to the current one plus `params.Upcoming` later ones,
// with their task counts. The total is the number of listed sprints.
func (i *Instance) ListSprints(
	ctx context.Context,
	project types.IDV7,
	params ListSprintsParams,
	tx ...pgx.Tx,
) ([]Sprint, int64, error) {
	settings, err := i.sprintSettings(ctx, project, tx...)
	if err != nil {
		return nil, 0, err
	}
	total := int64(settings.Current) + int64(max(params.Upcoming, 0))
	sprints := []Sprint{}
	for n := int64(params.Offset) + 1; n <= total && len(sprints) < int(params.Limit); n++ {
		sprints = append(sprints, settings.Sprint(int32(n)))
	}
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	if err = i.countSprintTasks(ctx, q, project, sprints); err != nil {
		return nil, 0, err
	}
	return sprints, total, nil
}

// CloseSprint closes the current sprint of a project, in one
// transaction: its open tasks (neither completed nor archived) move to
// the next sprint, which becomes current. Completed and archived tasks
// stay in the closed sprint. Records a `complete` activity on subject
// `sprint` (subject id = project, details = closed sprint number) and
// returns the new current sprint.
func (i *Instance) CloseSprint(
	ctx context.Context,
	project types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Sprint, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Sprint{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	// The project lock serializes closes (and task placement) per project.
	if err = i.lockProjectTasks(ctx, q, project); err != nil {
		return Sprint{}, err
	}
	row, err := q.SelectProjectByID(ctx, project)
	if db.IsErrNotFound(err) {
		return Sprint{}, ErrNoSuchProject
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read project before closing its sprint")
		return Sprint{}, db.Error(err)
	}
	settings := sprintSettingsFromDB(&row.Project)
	if !settings.Enabled {
		return Sprint{}, ErrSprintsDisabled
	}
	closing := settings.Current

	if _, err = q.MoveSprintOpenTasks(
		ctx,
		&repository.MoveSprintOpenTasksParams{Project: project, Sprint: closing},
	); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to move the open tasks of the closed sprint")
		return Sprint{}, db.Error(err)
	}
	next, err := q.AdvanceProjectSprint(ctx, &repository.AdvanceProjectSprintParams{ID: project, Sprint: closing})
	if db.IsErrNotFound(err) {
		return Sprint{}, ErrSprintAlreadyClosed
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to advance the project sprint")
		return Sprint{}, db.Error(err)
	}
	settings.Current = next
	current := []Sprint{settings.Sprint(next)}
	if err = i.countSprintTasks(ctx, q, project, current); err != nil {
		return Sprint{}, err
	}
	if actor != nil {
		details := strconv.Itoa(int(closing))
		if _, err = i.RecordActivity(ctx, RecordActivityParams{
			User:      *actor,
			Project:   project,
			Subject:   repository.ProjectActivitySubjectSprint,
			SubjectID: project,
			Action:    repository.ProjectActivityActionComplete,
			Details:   &details,
		}, tx[0]); err != nil {
			return Sprint{}, err
		}
		// Closing a sprint starts the next one.
		if _, err = i.RecordActivity(ctx, RecordActivityParams{
			User:      *actor,
			Project:   project,
			Subject:   repository.ProjectActivitySubjectSprint,
			SubjectID: project,
			Action:    repository.ProjectActivityActionCreate,
			Details:   new(strconv.Itoa(int(next))),
		}, tx[0]); err != nil {
			return Sprint{}, err
		}
	}

	if err = i.publishEvent(ctx, tx[0], project, EventSprintClosed, eventData{Sprint: new(closing)}); err != nil {
		return Sprint{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Sprint{}, err
	}
	// The cached project carries the current sprint.
	i.cache.Delete(ctx, getProjectIDCacheKey(project))
	return current[0], nil
}

// countSprintTasks fills the task counts of `sprints`, in place.
func (i *Instance) countSprintTasks(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	sprints []Sprint,
) error {
	if len(sprints) == 0 {
		return nil
	}
	numbers := make([]int32, len(sprints))
	for k, sp := range sprints {
		numbers[k] = sp.Number
	}
	rows, err := q.CountSprintTasks(ctx, &repository.CountSprintTasksParams{Project: project, Sprints: numbers})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count sprint tasks")
		return db.Error(err)
	}
	for _, r := range rows {
		for k := range sprints {
			if sprints[k].Number == r.Sprint {
				sprints[k].TasksCount, sprints[k].DoneTasksCount = r.TasksCount, r.DoneTasksCount
			}
		}
	}
	return nil
}

// sprintSettings returns the sprint settings of an enabled project, or
// [ErrSprintsDisabled].
func (i *Instance) sprintSettings(ctx context.Context, project types.IDV7, tx ...pgx.Tx) (SprintSettings, error) {
	p, err := i.Get(ctx, project, tx...)
	if err != nil {
		return SprintSettings{}, err
	}
	settings := p.Sprints()
	if !settings.Enabled {
		return SprintSettings{}, ErrSprintsDisabled
	}
	return settings, nil
}

// validateTaskSprint checks that a task of `project` can be planned in
// sprint `sprint`: sprints are enabled, the task is top-level, and the
// sprint is the current one or a later one.
func (i *Instance) validateTaskSprint(
	ctx context.Context,
	project types.IDV7,
	subTask bool,
	sprint int32,
	tx ...pgx.Tx,
) error {
	if subTask {
		return ErrSprintOnSubTask
	}
	if sprint < 1 {
		return ErrInvalidSprint
	}
	settings, err := i.sprintSettings(ctx, project, tx...)
	if err != nil {
		return err
	}
	if sprint < settings.Current {
		return ErrClosedSprint
	}
	return nil
}

// prepareSprintChange runs before an [Instance.UpdateTask] that sets or
// clears the sprint: sprints must be enabled, and a new sprint must be
// valid for the task (see [Instance.validateTaskSprint]).
func (i *Instance) prepareSprintChange(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	sprint types.Patch[int32],
	tx ...pgx.Tx,
) error {
	row, err := q.SelectTaskByID(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read task before sprint change")
		return db.Error(err)
	}
	if sprint.Value == nil {
		_, err = i.sprintSettings(ctx, row.Task.Project, tx...)
		return err
	}
	return i.validateTaskSprint(ctx, row.Task.Project, row.Task.ParentTask.Valid, *sprint.Value, tx...)
}

// validateBulkSprint checks the sprint of a bulk update: setting or
// clearing requires sprints to be enabled, and a new sprint must not be
// closed. Sub-tasks are checked on the updated rows.
func (i *Instance) validateBulkSprint(
	ctx context.Context,
	project types.IDV7,
	sprint types.Patch[int32],
	tx ...pgx.Tx,
) error {
	switch {
	case !sprint.Set:
		return nil
	case sprint.Value == nil:
		_, err := i.sprintSettings(ctx, project, tx...)
		return err
	default:
		return i.validateTaskSprint(ctx, project, false, *sprint.Value, tx...)
	}
}

// validateBoardSprints checks a board's sprint filter: sprint numbers
// from 1, and sprints enabled when the filter is used.
func (i *Instance) validateBoardSprints(
	ctx context.Context,
	project types.IDV7,
	sprints []int32,
	current bool,
	tx ...pgx.Tx,
) error {
	if len(sprints) == 0 && !current {
		return nil
	}
	for _, n := range sprints {
		if n < 1 {
			return ErrInvalidSprint
		}
	}
	_, err := i.sprintSettings(ctx, project, tx...)
	return err
}

// sprintSettingsFromDB reads the sprint settings of a project row.
func sprintSettingsFromDB(p *repository.Project) SprintSettings {
	s := SprintSettings{
		Enabled:   p.SprintsEnabled,
		BeginDate: db.ToDatePTR(p.SprintBeginDate),
		Current:   p.CurrentSprint,
	}
	if p.SprintStartDay.Valid {
		day := isoToWeekday(p.SprintStartDay.Int16)
		s.StartDay = &day
	}
	if p.SprintLengthDays.Valid {
		length := p.SprintLengthDays.Int32
		s.LengthDays = &length
	}
	return s
}

// sprintSettingsToDB returns the column values of sprint settings.
func sprintSettingsToDB(s SprintSettings) (pgtype.Int2, pgtype.Int4, pgtype.Date) {
	var day pgtype.Int2
	if s.StartDay != nil {
		day = db.FromInt2(weekdayToISO(*s.StartDay))
	}
	return day, db.FromInt4PTR(s.LengthDays), db.FromDatePTR(s.BeginDate)
}

// weekdayToISO and isoToWeekday convert between [time.Weekday] (Sunday =
// 0) and the stored ISO day (Monday = 1 ... Sunday = 7).
func weekdayToISO(d time.Weekday) int16 {
	if d == time.Sunday {
		return 7
	}
	return int16(d)
}

func isoToWeekday(d int16) time.Weekday {
	return time.Weekday(d % 7)
}

// toDate truncates a time to its date, at UTC midnight.
func toDate(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// prepareTaskPlanning runs the milestone and sprint checks of an
// [Instance.UpdateTask] that sets or clears them.
func (i *Instance) prepareTaskPlanning(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	params UpdateTaskParams,
	tx ...pgx.Tx,
) error {
	if params.Milestone.Set {
		if err := i.prepareMilestoneChange(ctx, q, id, params.Milestone, tx...); err != nil {
			return err
		}
	}
	if params.Sprint.Set {
		return i.prepareSprintChange(ctx, q, id, params.Sprint, tx...)
	}
	return nil
}

// bulkSubTaskError refuses a bulk update setting a milestone or a sprint
// on rows that include a sub-task.
func bulkSubTaskError(params BulkUpdateTasksParams, rows []*repository.Task) error {
	if !hasSubTask(rows) {
		return nil
	}
	if params.Milestone.Value != nil {
		return ErrMilestoneOnSubTask
	}
	if params.Sprint.Value != nil {
		return ErrSprintOnSubTask
	}
	return nil
}
