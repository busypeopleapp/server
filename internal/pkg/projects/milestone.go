package projects

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchMilestone is returned when a requested milestone does not
	// exist, or does not belong to the expected project.
	ErrNoSuchMilestone = errors.New("no such milestone")
	// ErrInvalidMilestoneName is returned when a milestone name is empty
	// or exceeds [MaxMilestoneNameLength].
	ErrInvalidMilestoneName = errors.New("invalid milestone name")
	// ErrUsedMilestoneName is returned when another milestone of the
	// project already has that name.
	ErrUsedMilestoneName = errors.New("milestone name already used in this project")
	// ErrMilestonesDisabled is returned when writing milestones (or a
	// task's or board's milestones) of a project that has them turned
	// off. Disabled milestones are hidden, not deleted.
	ErrMilestonesDisabled = errors.New("milestones are disabled for this project")
	// ErrMilestoneOnSubTask is returned when a milestone is set on a
	// sub-task: only top-level tasks belong to milestones.
	ErrMilestoneOnSubTask = errors.New("sub-tasks cannot belong to a milestone")
)

// MaxMilestoneNameLength is the application-level limit for a milestone
// name.
const MaxMilestoneNameLength = 128

// activityDetailMilestone is the activity detail recorded when a task's
// milestone changes.
const activityDetailMilestone = "milestone"

// Milestone is a milestone of a project. Top-level tasks may belong to
// one milestone (see [Task.Milestone]).
//
// `DescriptionDocument` references the internal document holding the
// description, like a task description; deleting the milestone deletes
// it. `CompletedAt` is set while the milestone is completed.
type Milestone struct {
	ID                  types.IDV7
	Project             types.IDV7
	Name                string
	DueDate             *time.Time
	DescriptionDocument types.NullIDV7
	CompletedAt         *time.Time
	CreatedAt           time.Time
	UpdatedAt           time.Time
	// TasksCount is the number of tasks linked to the milestone, in any
	// state. Populated by the read paths (GetMilestone, ListMilestones);
	// 0 on values returned by writes.
	TasksCount int64
}

// CreateMilestoneParams carries the fields of a new milestone. `Actor`
// is recorded on the activity feed (nil skips it).
type CreateMilestoneParams struct {
	Project             types.IDV7
	Name                string
	DueDate             *time.Time
	DescriptionDocument *types.IDV7
	Actor               *types.IDV7
}

// UpdateMilestoneParams is a partial update. `Name` and
// `DescriptionDocument` are pointers (nil means no change; a description
// document, once attached, stays). `DueDate` is a [types.Patch]: unset
// means no change, a nil value removes the due date.
type UpdateMilestoneParams struct {
	Name                *string
	DueDate             types.Patch[time.Time]
	DescriptionDocument *types.IDV7
	Actor               *types.IDV7
}

// CreateMilestone validates and inserts a milestone. The project must
// have milestones enabled.
func (i *Instance) CreateMilestone(ctx context.Context, params CreateMilestoneParams, tx ...pgx.Tx) (Milestone, error) {
	if err := validateMilestoneName(params.Name); err != nil {
		return Milestone{}, err
	}
	if err := i.requireMilestonesEnabled(ctx, params.Project, tx...); err != nil {
		return Milestone{}, err
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Milestone{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	row, err := q.InsertProjectMilestone(ctx, &repository.InsertProjectMilestoneParams{
		Project:             params.Project,
		Name:                params.Name,
		DueDate:             db.FromTimePTR(params.DueDate),
		DescriptionDocument: types.NewNullIDV7FromIDV7(params.DescriptionDocument),
	})
	if db.IsUniqueViolation(err) {
		return Milestone{}, ErrUsedMilestoneName
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to insert milestone")
		return Milestone{}, db.Error(err)
	}
	m := milestoneFromDB(row)

	if err = i.recordMilestoneActivity(
		ctx,
		tx[0],
		m,
		repository.ProjectActivityActionCreate,
		params.Actor,
		nil,
	); err != nil {
		return Milestone{}, err
	}
	if err = i.publishEvent(ctx, tx[0], m.Project, EventMilestoneCreated, eventData{ID: new(m.ID)}); err != nil {
		return Milestone{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Milestone{}, err
	}
	return m, nil
}

// GetMilestone retrieves a milestone by id, with its linked tasks
// count, whether milestones are enabled or not. Cross-project access and
// visibility must be enforced by the caller.
func (i *Instance) GetMilestone(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (Milestone, error) {
	return i.selectMilestone(ctx, repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...), id)
}

// GetMilestoneByDescriptionDocument returns the milestone whose
// description is the given internal document, or [ErrNoSuchMilestone].
func (i *Instance) GetMilestoneByDescriptionDocument(
	ctx context.Context,
	documentID types.IDV7,
	tx ...pgx.Tx,
) (Milestone, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectMilestoneByDescriptionDocument(ctx, types.NewNullIDV7FromIDV7(&documentID))
	if db.IsErrNotFound(err) {
		return Milestone{}, ErrNoSuchMilestone
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get milestone by description document")
		return Milestone{}, db.Error(err)
	}
	return milestoneFromDB(row), nil
}

// ListMilestones returns the milestones of a project with their linked
// tasks count, whether milestones are enabled or not: open ones first, then by due date (none last),
// then by name. Not paginated: projects have few milestones.
func (i *Instance) ListMilestones(ctx context.Context, project types.IDV7, tx ...pgx.Tx) ([]Milestone, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectProjectMilestones(ctx, project)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list milestones")
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, func(r *repository.SelectProjectMilestonesRow) Milestone {
		m := milestoneFromDB(&r.ProjectsMilestone)
		m.TasksCount = r.TasksCount
		return m
	}), nil
}

// UpdateMilestone partially updates a milestone. The project must have
// milestones enabled.
func (i *Instance) UpdateMilestone(
	ctx context.Context,
	id types.IDV7,
	params UpdateMilestoneParams,
	tx ...pgx.Tx,
) (Milestone, error) {
	if params.Name != nil {
		if err := validateMilestoneName(*params.Name); err != nil {
			return Milestone{}, err
		}
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Milestone{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if _, err = i.loadWritableMilestone(ctx, q, id, tx...); err != nil {
		return Milestone{}, err
	}

	row, err := q.UpdateProjectMilestone(ctx, &repository.UpdateProjectMilestoneParams{
		ID:                  id,
		Name:                db.FromStringPTR(params.Name),
		ClearDueDate:        params.DueDate.Clear(),
		DueDate:             db.FromTimePTR(params.DueDate.Value),
		DescriptionDocument: types.NewNullIDV7FromIDV7(params.DescriptionDocument),
	})
	if db.IsUniqueViolation(err) {
		return Milestone{}, ErrUsedMilestoneName
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to update milestone")
		return Milestone{}, db.Error(err)
	}
	m := milestoneFromDB(row)

	if err = i.recordMilestoneActivity(
		ctx,
		tx[0],
		m,
		repository.ProjectActivityActionUpdate,
		params.Actor,
		nil,
	); err != nil {
		return Milestone{}, err
	}
	// Reload for the linked tasks count, which the update doesn't return.
	if m, err = i.selectMilestone(ctx, q, id); err != nil {
		return Milestone{}, err
	}
	if err = i.publishEvent(ctx, tx[0], m.Project, EventMilestoneUpdated, eventData{ID: new(m.ID)}); err != nil {
		return Milestone{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Milestone{}, err
	}
	return m, nil
}

// SetMilestoneCompleted marks a milestone completed (or reopens it) and
// records a `complete` activity (detailed `reopened` when reopened). The project must have milestones
// enabled.
func (i *Instance) SetMilestoneCompleted(
	ctx context.Context,
	id types.IDV7,
	completed bool,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Milestone, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Milestone{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if _, err = i.loadWritableMilestone(ctx, q, id, tx...); err != nil {
		return Milestone{}, err
	}
	row, err := q.SetProjectMilestoneCompleted(ctx, &repository.SetProjectMilestoneCompletedParams{
		ID:        id,
		Completed: completed,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to set milestone completion")
		return Milestone{}, db.Error(err)
	}
	m := milestoneFromDB(row)

	if err = i.recordMilestoneActivity(
		ctx,
		tx[0],
		m,
		repository.ProjectActivityActionComplete,
		actor,
		completionDetails(completed),
	); err != nil {
		return Milestone{}, err
	}
	// Reload for the linked tasks count, which the update doesn't return.
	if m, err = i.selectMilestone(ctx, q, id); err != nil {
		return Milestone{}, err
	}
	if err = i.publishEvent(ctx, tx[0], m.Project, EventMilestoneUpdated, eventData{ID: new(m.ID)}); err != nil {
		return Milestone{}, err
	}
	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Milestone{}, err
	}
	return m, nil
}

// DeleteMilestone deletes a milestone, in one transaction: its tasks are
// unlinked (FK SET NULL), it is removed from the project's boards, and
// its description document is deleted. The project must have milestones
// enabled.
func (i *Instance) DeleteMilestone(ctx context.Context, id types.IDV7, actor *types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	m, err := i.loadWritableMilestone(ctx, q, id, tx...)
	if err != nil {
		return err
	}
	if _, err = q.DeleteProjectMilestone(ctx, id); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete milestone")
		return db.Error(err)
	}
	if err = q.RemoveMilestoneFromProjectBoards(ctx, &repository.RemoveMilestoneFromProjectBoardsParams{
		Project:   m.Project,
		Milestone: id,
	}); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to remove deleted milestone from boards")
		return db.Error(err)
	}
	if m.DescriptionDocument.Valid {
		if err = q.DeleteMilestoneDescriptionDocument(ctx, m.DescriptionDocument.IDV7); err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to delete milestone description document")
			return db.Error(err)
		}
	}

	if err = i.recordMilestoneActivity(ctx, tx[0], m, repository.ProjectActivityActionDelete, actor,
		nil); err != nil {
		return err
	}
	if err = i.publishEvent(ctx, tx[0], m.Project, EventMilestoneDeleted, eventData{ID: new(id)}); err != nil {
		return err
	}
	return db.CommitIfOwned(ctx, &ownTx)
}

// selectMilestone reads a milestone with its linked tasks count.
func (i *Instance) selectMilestone(ctx context.Context, q repository.TXQuerier, id types.IDV7) (Milestone, error) {
	row, err := q.SelectProjectMilestoneWithTasksCount(ctx, id)
	if db.IsErrNotFound(err) {
		return Milestone{}, ErrNoSuchMilestone
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get milestone")
		return Milestone{}, db.Error(err)
	}
	m := milestoneFromDB(&row.ProjectsMilestone)
	m.TasksCount = row.TasksCount
	return m, nil
}

// loadWritableMilestone loads a milestone for a write and checks that
// its project has milestones enabled.
func (i *Instance) loadWritableMilestone(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	tx ...pgx.Tx,
) (Milestone, error) {
	row, err := q.SelectProjectMilestoneByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Milestone{}, ErrNoSuchMilestone
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to load milestone")
		return Milestone{}, db.Error(err)
	}
	m := milestoneFromDB(row)
	if err = i.requireMilestonesEnabled(ctx, m.Project, tx...); err != nil {
		return Milestone{}, err
	}
	return m, nil
}

// requireMilestonesEnabled returns [ErrMilestonesDisabled] when the
// project has milestones turned off.
func (i *Instance) requireMilestonesEnabled(ctx context.Context, project types.IDV7, tx ...pgx.Tx) error {
	p, err := i.Get(ctx, project, tx...)
	if err != nil {
		return err
	}
	if !p.MilestonesEnabled() {
		return ErrMilestonesDisabled
	}
	return nil
}

// validateTaskMilestone checks that `milestone` can be set on a task of
// `project`: milestones are enabled, the milestone belongs to the
// project, and the task is top-level.
func (i *Instance) validateTaskMilestone(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	subTask bool,
	milestone types.IDV7,
	tx ...pgx.Tx,
) error {
	if subTask {
		return ErrMilestoneOnSubTask
	}
	if err := i.requireMilestonesEnabled(ctx, project, tx...); err != nil {
		return err
	}
	row, err := q.SelectProjectMilestoneByID(ctx, milestone)
	if db.IsErrNotFound(err) || (err == nil && row.Project != project) {
		return ErrNoSuchMilestone
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to load milestone for task validation")
		return db.Error(err)
	}
	return nil
}

// recordMilestoneActivity records a project activity on a milestone.
// Skipped when `actor` is nil, like task activities.
func (i *Instance) recordMilestoneActivity(
	ctx context.Context,
	tx pgx.Tx,
	m Milestone,
	action repository.ProjectActivityAction,
	actor *types.IDV7,
	details *string,
) error {
	if actor == nil {
		return nil
	}
	_, err := i.RecordActivity(ctx, RecordActivityParams{
		User:      *actor,
		Project:   m.Project,
		Subject:   repository.ProjectActivitySubjectMilestone,
		SubjectID: m.ID,
		Action:    action,
		Details:   details,
	}, tx)
	return err
}

func validateMilestoneName(name string) error {
	if name == "" || len(name) > MaxMilestoneNameLength {
		return ErrInvalidMilestoneName
	}
	return nil
}

func milestoneFromDB(r *repository.ProjectsMilestone) Milestone {
	return Milestone{
		ID:                  r.ID,
		Project:             r.Project,
		Name:                r.Name,
		DueDate:             db.ToTimePTR(r.DueDate),
		DescriptionDocument: r.DescriptionDocument,
		CompletedAt:         db.ToTimePTR(r.CompletedAt),
		CreatedAt:           r.CreatedAt,
		UpdatedAt:           r.UpdatedAt,
	}
}

// prepareMilestoneChange runs before an [Instance.UpdateTask] that sets
// or clears the milestone: milestones must be enabled, and a new
// milestone must belong to the task's project and the task be
// top-level.
func (i *Instance) prepareMilestoneChange(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	milestone types.Patch[types.IDV7],
	tx ...pgx.Tx,
) error {
	row, err := q.SelectTaskByID(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read task before milestone change")
		return db.Error(err)
	}
	if milestone.Value == nil {
		return i.requireMilestonesEnabled(ctx, row.Task.Project, tx...)
	}
	return i.validateTaskMilestone(ctx, q, row.Task.Project, row.Task.ParentTask.Valid, *milestone.Value, tx...)
}

// validateBulkMilestone checks the milestone of a bulk update: setting
// or clearing requires milestones to be enabled, and a new milestone
// must belong to the project. Sub-tasks are checked on the updated rows.
func (i *Instance) validateBulkMilestone(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	milestone types.Patch[types.IDV7],
	tx ...pgx.Tx,
) error {
	switch {
	case !milestone.Set:
		return nil
	case milestone.Value == nil:
		return i.requireMilestonesEnabled(ctx, project, tx...)
	default:
		return i.validateTaskMilestone(ctx, q, project, false, *milestone.Value, tx...)
	}
}

// hasSubTask reports whether any of the rows is a sub-task.
func hasSubTask(rows []*repository.Task) bool {
	for _, r := range rows {
		if r.ParentTask.Valid {
			return true
		}
	}
	return false
}
