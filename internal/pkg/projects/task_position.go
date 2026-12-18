package projects

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

// ErrInvalidTaskAnchor is returned by [Instance.MoveTask] when the
// `After` task does not exist, is the moved task itself, or is not in
// the group the task is moved to.
var ErrInvalidTaskAnchor = errors.New("anchor task is not in the target group")

var (
	// ErrTaskOwnParent is returned by [Instance.MoveTask] when a task is
	// moved under itself.
	ErrTaskOwnParent = errors.New("a task cannot be its own parent")
	// ErrTaskHasSubTasks is returned by [Instance.MoveTask] when a task
	// with sub-tasks (archived ones included) is moved under another task:
	// tasks nest at a single level.
	ErrTaskHasSubTasks = errors.New("a task with sub-tasks cannot become a sub-task")
	// ErrParentArchived is returned by [Instance.MoveTask] when the new
	// parent is archived.
	ErrParentArchived = errors.New("parent task is archived")
)

// activityDetailPosition is the activity detail recorded when a task's
// manual order changes (see [Instance.MoveTask]).
const activityDetailPosition = "position"

// MoveTaskParams describes a manual reorder for [Instance.MoveTask].
//
// `Parent` follows [types.Patch]: unset keeps the current parent, a nil
// value makes the task a task of its own, a value moves it under that
// task of the same project. The task keeps its status, unless `Status`
// is set. Under a parent, it leaves its milestone and sprint.
//
// `Status` follows [types.Patch]: unset keeps the current status, a nil
// value moves the task to the todo column, a value moves it to that
// status. For a sub-task, the status changes but its place among its
// siblings is decided by `After` alone. `After` is the task to place it
// behind, in the target group; nil puts it first. `Reopen` also clears
// the task's completion in the same transaction, as
// [Instance.SetTaskCompleted] with false would, or [Instance.SetTaskClosed]
// with false for a closed task (no-op when the task is not done).
type MoveTaskParams struct {
	Task   types.IDV7
	Parent types.Patch[types.IDV7]
	Status types.Patch[types.IDV7]
	After  *types.IDV7
	Reopen bool
	Actor  *types.IDV7
}

// MoveTask changes a task's place in the manual order, and its status
// when `Status` is set.
//
// Ordering groups: a top-level task is ordered within its (project,
// status) column, a NULL status being the implicit "todo" column; a
// sub-task is ordered among its siblings, whatever their status.
// Positions are dense and 0-based. The task leaves its group (the gap
// closes) and is inserted in the target group, whose tasks shift to make
// room. The project row is locked for the transaction, so concurrent
// moves in a project are serialized.
//
// Only the moved task emits `TaskUpdated` and activities: a `parent`
// activity when its parent changes (with the new parent, see
// [ActivityDetailParent]), a `status` activity when its status changes,
// otherwise a `position` activity when its place changes. Tasks that only
// shift get neither. When the parent changes, the old and new parents
// also get a live `task.updated`: their sub-task counts changed. A move
// that changes nothing emits nothing.
//
// A new parent must be a top-level task of the project ([ErrNoSuchTask]
// otherwise, [ErrSubTaskNesting] for a sub-task), not archived
// ([ErrParentArchived]) and not the task itself ([ErrTaskOwnParent]); a
// task with sub-tasks cannot move under one ([ErrTaskHasSubTasks]).
func (i *Instance) MoveTask(ctx context.Context, params MoveTaskParams, tx ...pgx.Tx) (Task, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Task{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	t, err := i.lockTask(ctx, q, params.Task)
	if err != nil {
		return Task{}, err
	}

	pl, err := i.movePlacement(ctx, q, t, params)
	if err != nil {
		return Task{}, err
	}
	moved, err := i.placeAndAnnounce(ctx, q, tx[0], t, pl, params.Actor)
	if err != nil {
		return Task{}, err
	}
	reopen := params.Reopen && t.CompletedAt != nil
	if reopen {
		activity := moved.Activity
		if moved, err = i.reopenTask(ctx, q, tx[0], moved.ID, t.Closed, params.Actor); err != nil {
			return Task{}, err
		}
		moved.Activity = activity
	}
	if moved, err = i.loadTaskLabels(ctx, moved, tx...); err != nil {
		return Task{}, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Task{}, err
	}
	if reopen {
		// Reopening shifts the opened-tasks count of the cached project.
		i.cache.Delete(ctx, getProjectIDCacheKey(moved.Project))
	}
	return moved, nil
}

// placement is where a move puts a task: its new parent, status and
// position, and the ordering groups it leaves and joins.
type placement struct {
	from, to taskGroup
	parent   types.NullIDV7
	status   types.NullIDV7
	pos      int32
}

// movePlacement validates a move of `t` and returns where it puts it.
func (i *Instance) movePlacement(
	ctx context.Context,
	q repository.TXQuerier,
	t Task,
	params MoveTaskParams,
) (placement, error) {
	newParent, err := i.moveTargetParent(ctx, q, t, params.Parent)
	if err != nil {
		return placement{}, err
	}
	newStatus, err := i.moveTargetStatus(ctx, q, t, params.Status)
	if err != nil {
		return placement{}, err
	}
	pl := placement{
		from:   groupOf(t.ParentTask, t.Status),
		to:     groupOf(newParent, newStatus),
		parent: newParent,
		status: newStatus,
	}
	if pl.pos, err = i.anchoredPosition(ctx, q, t, pl.from, pl.to, params.After); err != nil {
		return placement{}, err
	}
	return pl, nil
}

// moveTargetParent returns the parent `t` ends up with for a move:
// unchanged when `parent` is unset or names the current parent, none for
// a nil value, otherwise the validated new parent.
func (i *Instance) moveTargetParent(
	ctx context.Context,
	q repository.TXQuerier,
	t Task,
	parent types.Patch[types.IDV7],
) (types.NullIDV7, error) {
	switch {
	case !parent.Set:
		return t.ParentTask, nil
	case parent.Value == nil:
		return types.NullIDV7{}, nil
	case t.ParentTask.Valid && t.ParentTask.IDV7 == *parent.Value:
		return t.ParentTask, nil
	case *parent.Value == t.ID:
		return types.NullIDV7{}, ErrTaskOwnParent
	}
	row, err := q.SelectTaskByID(ctx, *parent.Value)
	if db.IsErrNotFound(err) {
		return types.NullIDV7{}, ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read new parent task")
		return types.NullIDV7{}, db.Error(err)
	}
	switch {
	case row.Task.Project != t.Project:
		return types.NullIDV7{}, ErrNoSuchTask
	case row.Task.ParentTask.Valid:
		return types.NullIDV7{}, fmt.Errorf("%w: %s", ErrSubTaskNesting, row.Task.ID.String())
	case row.Task.ArchivedAt.Valid:
		return types.NullIDV7{}, ErrParentArchived
	}
	if !t.IsSubTask() {
		n, cerr := q.CountSubTasksOfTask(ctx, types.NewNullIDV7FromIDV7(&t.ID))
		if cerr != nil {
			i.logger.With(zap.Error(cerr)).Warn("failed to count sub-tasks of moved task")
			return types.NullIDV7{}, db.Error(cerr)
		}
		if n > 0 {
			return types.NullIDV7{}, ErrTaskHasSubTasks
		}
	}
	return types.NewNullIDV7FromIDV7(parent.Value), nil
}

// moveTargetStatus returns the status `t` ends up with for a move:
// unchanged when `status` is unset, otherwise the patched value, which
// is validated when it is a status (clearing back to todo is always
// allowed).
func (i *Instance) moveTargetStatus(
	ctx context.Context,
	q repository.TXQuerier,
	t Task,
	status types.Patch[types.IDV7],
) (types.NullIDV7, error) {
	if !status.Set {
		return t.Status, nil
	}
	if status.Value != nil {
		if err := i.validateStatusTransition(ctx, q, t.Project, t.Status.IDV7, *status.Value); err != nil {
			return types.NullIDV7{}, err
		}
	}
	return types.NewNullIDV7FromIDV7(status.Value), nil
}

// placeAndAnnounce moves `t` to placement `pl`, then emits `TaskUpdated`
// and its activities: `parent` when its parent changed, `status` when its
// status did, `position` when only its place did, `milestone` and
// `sprint` when it left them under a parent. A new parent also
// announces the old and new parents. When nothing changes, it returns `t`
// and emits nothing.
func (i *Instance) placeAndAnnounce(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	t Task,
	pl placement,
	actor *types.IDV7,
) (Task, error) {
	parentChanged := !sameNullID(t.ParentTask, pl.parent)
	statusChanged := !sameNullID(t.Status, pl.status)
	placeChanged := pl.from != pl.to || pl.pos != t.Position
	if !parentChanged && !statusChanged && !placeChanged {
		return t, nil
	}

	moved, err := i.placeTask(ctx, q, t, pl)
	if err != nil {
		return Task{}, err
	}
	if err = i.publishTaskUpdated(ctx, tx, moved); err != nil {
		return Task{}, err
	}
	if parentChanged {
		if err = i.publishParentsUpdated(ctx, tx, []Task{t, moved}); err != nil {
			return Task{}, err
		}
		if err = i.recordTaskParentActivity(ctx, tx, moved, actor); err != nil {
			return Task{}, err
		}
	}
	// A parent or status change is the meaningful event: the new place
	// that comes with it is not logged on its own.
	var details []string
	switch {
	case statusChanged:
		details = []string{activityDetailStatus}
	case !parentChanged:
		details = []string{activityDetailPosition}
	}
	if len(details) > 0 {
		if moved.Activity, err = i.recordTaskUpdateActivities(ctx, tx, moved, details, t.Status, actor); err != nil {
			return Task{}, err
		}
	}
	if err = i.recordPlanningLeft(ctx, tx, t, moved, actor); err != nil {
		return Task{}, err
	}
	return moved, nil
}

// recordPlanningLeft records what a task moved under a parent left: an
// `update` activity detailed `milestone` with the milestone it had, and
// one detailed `sprint` with the sprint it had. Their subject is
// `sub_task`, the moved task's.
func (i *Instance) recordPlanningLeft(ctx context.Context, tx pgx.Tx, before, moved Task, actor *types.IDV7) error {
	if actor == nil {
		return nil
	}
	if before.Milestone.Valid && !moved.Milestone.Valid {
		params := taskActivityParams(moved, repository.ProjectActivityActionUpdate, *actor,
			new(activityDetailMilestone))
		params.PreviousMilestone = new(before.Milestone.IDV7)
		if _, err := i.RecordActivity(ctx, params, tx); err != nil {
			return fmt.Errorf("failed to record task activity: %w", err)
		}
	}
	if before.Sprint != nil && moved.Sprint == nil {
		params := taskActivityParams(moved, repository.ProjectActivityActionUpdate, *actor, new(activityDetailSprint))
		params.PreviousSprint = new(*before.Sprint)
		if _, err := i.RecordActivity(ctx, params, tx); err != nil {
			return fmt.Errorf("failed to record task activity: %w", err)
		}
	}
	return nil
}

// recordTaskParentActivity records the move of `t` under its new parent,
// or out of its old one: an `update` activity detailed `parent`, its
// subject by `t`'s new state, carrying the new parent.
func (i *Instance) recordTaskParentActivity(ctx context.Context, tx pgx.Tx, t Task, actor *types.IDV7) error {
	if actor == nil {
		return nil
	}
	params := taskActivityParams(t, repository.ProjectActivityActionUpdate, *actor, new(ActivityDetailParent))
	if t.ParentTask.Valid {
		params.Parent = new(t.ParentTask.IDV7)
	}
	if _, err := i.RecordActivity(ctx, params, tx); err != nil {
		return fmt.Errorf("failed to record task activity: %w", err)
	}
	return nil
}

// reopenTask clears a task's completion and emits what
// [Instance.SetTaskCompleted] with false emits: `TaskCompleted` with
// `Completed: false` and a `complete` activity, detailed `reopened`. A
// `closed` task is reopened as [Instance.SetTaskClosed] with false
// reopens it: `TaskCompleted` with `Closed` and a `close` activity.
func (i *Instance) reopenTask(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	id types.IDV7,
	closed bool,
	actor *types.IDV7,
) (Task, error) {
	app, appName := viaapp.Columns(ctx)
	row, err := q.SetTaskCompleted(ctx, &repository.SetTaskCompletedParams{
		ID: id, Column2: false, ViaApp: app, ViaAppName: appName,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to reopen moved task")
		return Task{}, db.Error(err)
	}
	t := taskFromDB(row)
	action := repository.ProjectActivityActionComplete
	if closed {
		action = repository.ProjectActivityActionClose
		err = i.publishTaskClosed(ctx, tx, t, false, true)
	} else {
		err = i.publishTaskCompleted(ctx, tx, t, false, true)
	}
	if err != nil {
		return Task{}, err
	}
	if err = i.recordTaskActivity(ctx, tx, t, action, actor, completionDetails(false)); err != nil {
		return Task{}, err
	}
	return t, nil
}

// placeTask takes `t` out of group `pl.from` (closing its gap), makes
// room at `pl.pos` in group `pl.to`, and stores its new parent, status
// and position.
func (i *Instance) placeTask(ctx context.Context, q repository.TXQuerier, t Task, pl placement) (Task, error) {
	if err := i.shiftGroup(ctx, q, t.Project, pl.from, t.Position+1, -1, &t.ID); err != nil {
		return Task{}, err
	}
	if err := i.shiftGroup(ctx, q, t.Project, pl.to, pl.pos, 1, &t.ID); err != nil {
		return Task{}, err
	}
	app, appName := viaapp.Columns(ctx)
	row, err := q.SetTaskPlacement(ctx, &repository.SetTaskPlacementParams{
		ID:         t.ID,
		ParentTask: pl.parent,
		Status:     pl.status,
		Position:   pl.pos,
		ViaApp:     app,
		ViaAppName: appName,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to set task placement")
		return Task{}, db.Error(err)
	}
	return taskFromDB(row), nil
}

// taskGroup identifies an ordering group: the sub-tasks of `parent`
// when it is valid, otherwise the top-level tasks with `status` (an
// invalid status being the todo column).
type taskGroup struct {
	parent types.IDV7
	status types.IDV7
	sub    bool
	todo   bool
}

// groupOf returns the ordering group of a task with this parent and
// status. A sub-task's status does not affect its group.
func groupOf(parent, status types.NullIDV7) taskGroup {
	if parent.Valid {
		return taskGroup{parent: parent.IDV7, sub: true}
	}
	if !status.Valid {
		return taskGroup{todo: true}
	}
	return taskGroup{status: status.IDV7}
}

// sameNullID reports whether two nullable ids hold the same value.
func sameNullID(a, b types.NullIDV7) bool {
	if a.Valid != b.Valid {
		return false
	}
	return !a.Valid || a.IDV7 == b.IDV7
}

// lockTask locks the project of task `id` for the transaction and
// returns the task read under that lock, so its position is current.
func (i *Instance) lockTask(ctx context.Context, q repository.TXQuerier, id types.IDV7) (Task, error) {
	row, err := q.SelectTaskByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Task{}, ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read task before locking its project")
		return Task{}, db.Error(err)
	}
	if err = i.lockProjectTasks(ctx, q, row.Task.Project); err != nil {
		return Task{}, err
	}
	row, err = q.SelectTaskByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Task{}, ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read task under project lock")
		return Task{}, db.Error(err)
	}
	return taskWithCounts(&row.Task, row.SubTasksCount, row.SubTasksDoneCount, row.CommentsCount), nil
}

// lockProjectTasks locks the project row; see [repository.Queries.LockProjectTasks].
func (i *Instance) lockProjectTasks(ctx context.Context, q repository.TXQuerier, project types.IDV7) error {
	if err := q.LockProjectTasks(ctx, project); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to lock project for task ordering")
		return db.Error(err)
	}
	return nil
}

// shiftGroup adds `delta` to the position of the tasks of group `g`
// at or after `from`, leaving `exclude` (when set) untouched.
func (i *Instance) shiftGroup(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	g taskGroup,
	from, delta int32,
	exclude *types.IDV7,
) error {
	params := &repository.ShiftTaskPositionsParams{
		Project:      project,
		FromPosition: from,
		Delta:        delta,
		Exclude:      types.NewNullIDV7FromIDV7(exclude),
	}
	switch {
	case g.sub:
		params.ParentTask = types.NewNullIDV7FromIDV7(&g.parent)
	case !g.todo:
		params.Status = types.NewNullIDV7FromIDV7(&g.status)
	}
	if err := q.ShiftTaskPositions(ctx, params); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to shift task positions")
		return db.Error(err)
	}
	return nil
}

// anchoredPosition returns the position `t` takes in group `to` when
// placed right after `after` (first when nil), as it will be once `t`
// has left its current group `from`.
func (i *Instance) anchoredPosition(
	ctx context.Context,
	q repository.TXQuerier,
	t Task,
	from, to taskGroup,
	after *types.IDV7,
) (int32, error) {
	if after == nil {
		return 0, nil
	}
	if *after == t.ID {
		return 0, ErrInvalidTaskAnchor
	}
	row, err := q.SelectTaskByID(ctx, *after)
	if db.IsErrNotFound(err) {
		return 0, ErrInvalidTaskAnchor
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read anchor task")
		return 0, db.Error(err)
	}
	if row.Task.Project != t.Project || groupOf(row.Task.ParentTask, row.Task.Status) != to {
		return 0, ErrInvalidTaskAnchor
	}
	pos := row.Task.Position
	// Closing `t`'s gap moves the anchor up by one when it sits below
	// `t` in the same group.
	if from == to && pos > t.Position {
		pos--
	}
	return pos + 1, nil
}

// newTaskPosition makes room for a new task on top of its ordering group,
// or, when last, returns the position after the group's last task.
func (i *Instance) newTaskPosition(
	ctx context.Context,
	q repository.TXQuerier,
	project types.IDV7,
	params *repository.InsertTaskParams,
	last bool,
) (pgtype.Int4, error) {
	group := groupOf(params.ParentTask, params.Status)
	if !last {
		return db.FromInt4PTR[int32](nil), i.shiftGroup(ctx, q, project, group, 0, 1, nil)
	}
	countParams := &repository.CountTaskGroupParams{Project: project}
	switch {
	case group.sub:
		countParams.ParentTask = types.NewNullIDV7FromIDV7(&group.parent)
	case !group.todo:
		countParams.Status = types.NewNullIDV7FromIDV7(&group.status)
	}
	n, err := q.CountTaskGroup(ctx, countParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count a task group")
		return pgtype.Int4{}, db.Error(err)
	}
	return db.FromInt4(n), nil
}
