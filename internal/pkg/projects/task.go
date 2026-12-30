package projects

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchTask is returned when a requested task does not exist.
	ErrNoSuchTask = errors.New("no such task")
	// ErrInvalidTaskName is returned when a task name is empty or
	// exceeds [MaxTaskNameLength].
	ErrInvalidTaskName = errors.New("invalid task name")
	// ErrSubTaskNesting is returned when CreateTask is asked to attach
	// a sub-task to another sub-task — the schema permits a single
	// nesting level. Carries the would-be parent's id for diagnostics.
	ErrSubTaskNesting = errors.New("sub-tasks may not have sub-tasks")
	// ErrParentTaskMismatch is returned when a sub-task's `Project`
	// differs from its parent's `Project`. Sub-tasks inherit project
	// from their parent — passing inconsistent values is a bug.
	ErrParentTaskMismatch = errors.New("sub-task project does not match parent task project")
	// ErrNoTaskUpdates is returned by [Instance.BulkUpdateTasks] when
	// the caller didn't request any mutable field. The bulk path
	// refuses to touch `updated_at` for a no-op payload so the audit
	// trail stays clean.
	ErrNoTaskUpdates = errors.New("bulk update has no mutable fields set")
)

// TasksNotFoundError is returned by [Instance.BulkUpdateTasks] when at
// least one requested task id either doesn't exist or belongs to a
// different project. The transaction is rolled back so the batch
// stays atomic; callers surface the `Missing` slice to clients.
type TasksNotFoundError struct {
	Missing []types.IDV7
}

func (e TasksNotFoundError) Error() string {
	return fmt.Sprintf("tasks not found in project: %d missing id(s)", len(e.Missing))
}

const (
	// MaxTaskNameLength is the application-level limit for a task name.
	MaxTaskNameLength = 256
)

// Activity-detail values emitted on the `update` action when a task's
// status / due_date / assignee changes. Paired with `subject = task`
// (or `sub_task`) and `subject_id = task.ID` on the project_activity
// row so the feed can render "X changed status of task Y" instead of a
// generic "X updated task Y". Other update flavours (name, description
// document) emit no `details` — see [recordTaskUpdateActivities].
const (
	activityDetailStatus   = "status"
	activityDetailDueDate  = "due_date"
	activityDetailAssignee = "assignee"
)

// Task is a flat read-model for the `tasks` row.
//
// `ParentTask`, `Assignee`, `Status`, `CreatedBy` are flattened to
// `types.NullIDV7` so callers can check `Valid` rather than deal with
// pgtype. Date fields are `*time.Time` — nil indicates the column is
// NULL.
//
// `DescriptionDocument` references the (internal) document holding
// the task's description. Empty / zero when the task has no
// description doc attached yet; deleting the task cascades to the
// referenced document (versions + version-block links). See the
// [documents] package for the document model.
type Task struct {
	ID types.IDV7
	// Number is the human-friendly task number ("#123"), unique within
	// the workspace and assigned in creation order.
	Number              int64
	Project             types.IDV7
	ParentTask          types.NullIDV7
	Name                string
	DescriptionDocument types.NullIDV7
	Assignee            types.NullIDV7
	Status              types.NullIDV7
	// Milestone is the milestone the task belongs to (top-level tasks
	// only). Kept while the project has milestones disabled.
	Milestone types.NullIDV7
	// Sprint is the sprint number the task is planned in (top-level
	// tasks only). Kept while the project has sprints disabled.
	Sprint  *int32
	DueDate *time.Time
	// CompletedAt is when the task was done: completed, or closed when
	// Closed. A closed task is done without being completed, and counts as
	// done everywhere a completed one does.
	CompletedAt *time.Time
	Closed      bool
	ArchivedAt  *time.Time
	CreatedBy   types.NullIDV7
	CreatedAt   time.Time
	UpdatedAt   time.Time
	// Position is the 0-based manual order of the task inside its
	// ordering group: its (project, status) column for a top-level
	// task, its siblings for a sub-task. See [Instance.MoveTask].
	Position int32
	// SubTasksCount is the number of direct children of this task, archived
	// ones left out, and SubTasksDoneCount the completed ones among them.
	// Populated by read paths (GetTask / ListTasks) and by
	// [Instance.TaskFamily]; always 0 on freshly-inserted rows. Sub-tasks
	// themselves always report 0 since the schema only allows a single
	// nesting level.
	SubTasksCount     int64
	SubTasksDoneCount int64
	// CommentsCount is the number of the task's comments that are not
	// deleted, replies included. Populated like the sub-task counts.
	CommentsCount int64
	// Activity is the status, completion or archiving activity the call
	// that returned the task recorded ([Instance.UpdateTask] changing the
	// status, [Instance.SetTaskCompleted], [Instance.SetTaskArchived],
	// [Instance.MoveTask] changing the status or reopening); zero on read
	// paths, and when it recorded none.
	Activity types.NullIDV7
	// CreatedViaApp is the AI app the task was created with, UpdatedViaApp
	// the one of its last change (nil when a member made it in
	// BusyPeople).
	CreatedViaApp *viaapp.Mark
	UpdatedViaApp *viaapp.Mark
	// Labels are the task's labels, by category priority then value
	// position. Never nil on the tasks the public methods return.
	Labels []labels.Label
}

// IsSubTask reports whether the task carries a parent reference.
// Used to pick the activity subject (`task` vs `sub_task`).
func (t Task) IsSubTask() bool { return t.ParentTask.Valid }

// CreateTaskParams carries the columns settable at create time.
//
// `ParentTask` may be nil for a top-level task or set for a sub-task.
// When set, the parent must (a) exist, (b) belong to the same project
// as `Project`, and (c) itself be a top-level task (no nesting). All
// three are validated here.
//
// `DescriptionDocument` is an optional reference to an internal
// document holding the task's description. Callers wanting a
// description doc create it via the [documents] package (with
// `Internal=true`) before calling `CreateTask`. nil leaves the column
// NULL — the task has no description attached.
//
// `Actor` is the acting user; when nil no activity is recorded (system
// or seed flow). The same nil-skip rule applies to all task
// operations and matches the member/admin behavior — see
// `recordMemberActivity`.
type CreateTaskParams struct {
	Project             types.IDV7
	ParentTask          *types.IDV7
	Name                string
	DescriptionDocument *types.IDV7
	Assignee            *types.IDV7
	Status              *types.IDV7
	DueDate             *time.Time
	// Milestone links the new top-level task to a milestone of the
	// project (milestones must be enabled).
	Milestone *types.IDV7
	// Sprint plans the new top-level task in a sprint (sprints must be
	// enabled; not a closed sprint).
	Sprint *int32
	// Labels of the new task (any task, sub-tasks included): value ids of
	// the project's label categories. Duplicates are ignored.
	Labels []types.IDV7
	Actor  *types.IDV7
	// Last puts the new task at the end of its ordering group instead of
	// on top: sub-tasks created in a row keep the order they come in.
	Last bool
}

// UpdateTaskParams is a partial update. `Name` and
// `DescriptionDocument` are pointers: nil means "no change", and a
// description document has no clear path (once attached it stays). The
// clearable columns `Status`, `Assignee` and `DueDate` are
// [types.Patch]: unset means "no change", a nil value clears the column
// (a cleared status is the implicit "todo"), a value sets it. `Milestone`
// follows the same rule; setting or clearing it requires milestones to
// be enabled, and only top-level tasks can have one.
type UpdateTaskParams struct {
	Name                *string
	DescriptionDocument *types.IDV7
	Status              types.Patch[types.IDV7]
	Assignee            types.Patch[types.IDV7]
	DueDate             types.Patch[time.Time]
	Milestone           types.Patch[types.IDV7]
	// Sprint follows the same rule as Milestone; a new sprint must not be
	// closed.
	Sprint types.Patch[int32]
	// Labels replaces the task's labels (value ids) when non-nil (an empty
	// slice removes them all); nil leaves them unchanged.
	Labels *[]types.IDV7
	Actor  *types.IDV7
}

// CreateTask inserts a new task and emits the broker message + project
// activity in the same transaction. The task goes on top of its
// ordering group (position 0): the todo column, or its status column
// when created with a status, or the top of its siblings for a
// sub-task. The group shifts down by one; see [Instance.MoveTask]. With
// [CreateTaskParams.Last], it goes at the end of its group instead.
// Created in a status that completes tasks, it is completed at once.
func (i *Instance) CreateTask(
	ctx context.Context,
	params CreateTaskParams,
	tx ...pgx.Tx,
) (Task, error) {
	if params.Name == "" || len(params.Name) > MaxTaskNameLength {
		return Task{}, ErrInvalidTaskName
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Task{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	effect, err := i.validateNewTask(ctx, q, params, tx...)
	if err != nil {
		return Task{}, err
	}

	workspace, number, err := i.claimTaskNumber(ctx, q, params.Project, tx...)
	if err != nil {
		return Task{}, err
	}

	dbParams := &repository.InsertTaskParams{
		Project:   params.Project,
		Name:      params.Name,
		Milestone: types.NewNullIDV7FromIDV7(params.Milestone),
		Sprint:    db.FromInt4PTR(params.Sprint),
		Workspace: workspace,
		Number:    number,
	}
	if params.DescriptionDocument != nil {
		dbParams.DescriptionDocument = types.NewNullIDV7FromIDV7(params.DescriptionDocument)
	}
	if params.ParentTask != nil {
		dbParams.ParentTask = types.NewNullIDV7FromIDV7(params.ParentTask)
	}
	if params.Assignee != nil {
		dbParams.Assignee = types.NewNullIDV7FromIDV7(params.Assignee)
	}
	if params.Status != nil {
		dbParams.Status = types.NewNullIDV7FromIDV7(params.Status)
	}
	if params.DueDate != nil {
		dbParams.DueDate = db.FromTime(*params.DueDate)
	}
	if params.Actor != nil {
		dbParams.CreatedBy = types.NewNullIDV7FromIDV7(params.Actor)
	}

	if err = i.lockProjectTasks(ctx, q, params.Project); err != nil {
		return Task{}, err
	}
	if dbParams.Position, err = i.newTaskPosition(ctx, q, params.Project, dbParams, params.Last); err != nil {
		return Task{}, err
	}

	dbParams.ViaApp, dbParams.ViaAppName = viaapp.Columns(ctx)
	row, err := q.InsertTask(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to insert task")
		return Task{}, db.Error(err)
	}

	t := taskFromDB(row)
	t.Labels = []labels.Label{}
	if len(params.Labels) > 0 {
		if t.Labels, err = i.setTaskLabels(ctx, tx[0], t.ID, t.Project, params.Labels); err != nil {
			return Task{}, err
		}
	}

	if err = i.announceTaskCreated(ctx, tx[0], workspace, t, params); err != nil {
		return Task{}, err
	}
	if t, err = i.applyCompletion(ctx, q, tx[0], t, effect, params.Actor); err != nil {
		return Task{}, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Task{}, err
	}
	TasksCreatedTotal.Inc()
	countCompletion(effect)
	// New task is opened by default → opened-tasks count baked into
	// the cached project row is stale.
	i.cache.Delete(ctx, getProjectIDCacheKey(t.Project))
	return t, nil
}

// validateNewTask checks the references of a task about to be created:
// its parent, its status (validated as a transition from todo) and its
// milestone. It returns what the status does to the task's completion.
func (i *Instance) validateNewTask(
	ctx context.Context,
	q repository.TXQuerier,
	params CreateTaskParams,
	tx ...pgx.Tx,
) (completionEffect, error) {
	effect := completionKept
	if err := i.validateTaskParent(ctx, q, params.ParentTask, params.Project); err != nil {
		return effect, err
	}
	if params.Status != nil {
		completes, err := i.validateStatusTransition(ctx, q, params.Project, types.IDV7{}, *params.Status)
		if err != nil {
			return effect, err
		}
		if completes {
			effect = completionSet
		}
	}
	if params.Milestone != nil {
		if err := i.validateTaskMilestone(
			ctx,
			q,
			params.Project,
			params.ParentTask != nil,
			*params.Milestone,
			tx...); err != nil {
			return effect, err
		}
	}
	if params.Sprint != nil {
		return effect, i.validateTaskSprint(ctx, params.Project, params.ParentTask != nil, *params.Sprint, tx...)
	}
	return effect, nil
}

// taskSearch maps the task list's name search to its query arguments: a
// search like "123" or "#123" also matches that task number.
func taskSearch(name *string) (pgtype.Text, pgtype.Int8) {
	if name == nil {
		return pgtype.Text{}, pgtype.Int8{}
	}
	if number, ok := ParseTaskNumber(*name); ok {
		return db.FromString(*name), db.FromInt8(number)
	}
	return db.FromString(*name), pgtype.Int8{}
}

// GetTask retrieves a task by id. Cross-project access must be
// enforced by the caller (compare `Task.Project` against the request).
func (i *Instance) GetTask(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (Task, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	row, err := q.SelectTaskByID(ctx, id)
	if db.IsErrNotFound(err) {
		return Task{}, ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get task")
		return Task{}, db.Error(err)
	}
	return i.loadTaskLabels(
		ctx,
		taskWithCounts(&row.Task, row.SubTasksCount, row.SubTasksDoneCount, row.CommentsCount),
		tx...)
}

// GetTaskByDescriptionDocument returns the task whose
// `description_document` column equals `documentID`. Reverse lookup
// used by the documents domain to redirect internal-doc updates to a
// task activity entry. [ErrNoSuchTask] is the expected miss case
// (the document is internal but not a task description) so callers
// can branch on it without logging it as an error.
func (i *Instance) GetTaskByDescriptionDocument(
	ctx context.Context,
	documentID types.IDV7,
	tx ...pgx.Tx,
) (Task, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectTaskByDescriptionDocument(ctx, types.NewNullIDV7FromIDV7(&documentID))
	if db.IsErrNotFound(err) {
		return Task{}, ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to look up task by description document")
		return Task{}, db.Error(err)
	}
	return taskFromDB(row), nil
}

// DescribedTasks returns the tasks documents are the descriptions of, by
// document; one that is no task's description is left out. It checks no
// access.
func (i *Instance) DescribedTasks(
	ctx context.Context,
	docs []types.IDV7,
	tx ...pgx.Tx,
) (map[types.IDV7]types.IDV7, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectTasksByDescriptionDocuments(ctx, docs)
	if err != nil {
		i.logger.Warn("failed to look up tasks by description documents", zap.Error(err))
		return nil, db.Error(err)
	}
	out := make(map[types.IDV7]types.IDV7, len(rows))
	for _, r := range rows {
		out[r.Document] = r.Task
	}
	return out, nil
}

// ListTasksOrder selects the sort column for [Instance.ListTasks].
//
// Each value pairs with [ListTasksParams.OrderDesc] to flip the natural
// direction (see [ListTasksParams.OrderDesc] for the per-order
// defaults). Nullable columns (`assignee`, `due_date`, `done_at`) are
// sorted NULLS LAST in both directions so an "unassigned" / "no due
// date" / "still active" group always sits at the end of the page.
type ListTasksOrder string

// Ordering options for listing tasks.
const (
	// OrderTasksCreated sorts by id (UUIDv7 ⇒ creation time). Default.
	OrderTasksCreated ListTasksOrder = "created"
	// OrderTasksName sorts by LOWER(name) (case-insensitive).
	OrderTasksName ListTasksOrder = "name"
	// OrderTasksAssignee sorts by assignee uuid, unassigned tasks last.
	OrderTasksAssignee ListTasksOrder = "assignee"
	// OrderTasksDueDate sorts by due_date, no-due-date tasks last.
	OrderTasksDueDate ListTasksOrder = "due_date"
	// OrderTasksDoneAt sorts by COALESCE(archived_at, completed_at)
	// — when the task left the active list. Still-active tasks last.
	OrderTasksDoneAt ListTasksOrder = "done_at"
	// OrderTasksPosition sorts by the manual order (`position`, see
	// [Instance.MoveTask]). Only meaningful when the filters select a
	// single ordering group: one status of top-level tasks, or the
	// sub-tasks of one parent.
	OrderTasksPosition ListTasksOrder = "position"
)

// ListTasksParams carries the optional filters for [Instance.ListTasks].
//
// `Project` is required. `ParentTask` set ⇒ list sub-tasks of that
// parent; nil + `TopLevelOnly=true` ⇒ list top-level tasks only;
// neither ⇒ list everything in the project.
//
// `Assigned` / `WithStatus` are tri-state. `nil` ⇒ no filter on the
// column. A pointer to `true` ⇒ rows where the column IS NOT NULL
// (any assignee / any status). A pointer to `false` ⇒ rows where
// the column IS NULL (unassigned / no status); with values in the
// matching `Assignee` / `Status` slice, rows where the column is NULL or
// one of them. `WithMilestone` and `WithSprint` are the same for
// `Milestone` and `Sprint`.
//
// `Archived` and `Completed` are independent inclusion toggles. Both
// default false, which is the typical kanban-view default: hide
// archived AND completed tasks. Setting either to true *adds* that
// group back to the result set (it does NOT restrict to that group).
// `CompletedOnly` restricts the result to completed tasks (whatever
// `Completed` says); archived ones stay hidden unless `Archived`.
//
// `Order` chooses the sort column (default [OrderTasksCreated]).
// `OrderDesc` reverses the natural direction of `Order`:
//   - `OrderTasksCreated` / `OrderTasksDoneAt` default DESC (most
//     recent first); `OrderDesc=true` flips to ASC.
//   - `OrderTasksName` / `OrderTasksAssignee` / `OrderTasksDueDate`
//     default ASC; `OrderDesc=true` flips to DESC.
type ListTasksParams struct {
	Project      types.IDV7
	ParentTask   *types.IDV7
	TopLevelOnly bool
	Name         *string
	// Assignee — match tasks whose assignee is in this list.
	// Empty / nil ⇒ no filter. With `Assigned` *false, also
	// the unassigned tasks.
	Assignee []types.IDV7
	// Assigned tri-state: nil ⇒ no filter; *true ⇒ only tasks with an
	// assignee; *false ⇒ only unassigned tasks.
	Assigned *bool
	// Status — match tasks whose status is in this list.
	// Empty / nil ⇒ no filter. With `WithStatus` *false, also
	// the tasks without a status.
	Status []types.IDV7
	// WithStatus tri-state: nil ⇒ no filter; *true ⇒ only tasks with
	// a status; *false ⇒ only tasks without a status.
	WithStatus *bool
	// WithDue tri-state: nil ⇒ no filter; *true ⇒ only tasks with a
	// due date; *false ⇒ only tasks without a due date.
	WithDue *bool
	// DueAfter / DueBefore bound the `due_date` column (inclusive) when
	// set. Tasks without a due date are dropped by either bound (NULL
	// comparison), so the two compose into an inclusive
	// [DueAfter, DueBefore] window. nil ⇒ no bound on that side.
	DueAfter  *time.Time
	DueBefore *time.Time
	// Milestone — match tasks linked to one of these milestones.
	// Empty / nil ⇒ no filter. With `WithMilestone` *false,
	// also the tasks without a milestone.
	Milestone []types.IDV7
	// WithMilestone tri-state: nil ⇒ no filter; *true ⇒ only tasks with
	// a milestone; *false ⇒ only tasks without one.
	WithMilestone *bool
	// Sprint — match tasks planned in one of these sprints. Empty / nil
	// ⇒ no filter. With `WithSprint` *false, also the unplanned tasks.
	Sprint []int32
	// WithSprint tri-state: nil ⇒ no filter; *true ⇒ only planned tasks;
	// *false ⇒ only unplanned ones.
	WithSprint *bool
	// Labels keeps the tasks matching a label filter of the project's
	// categories. nil ⇒ no filter.
	Labels   *labels.Filter
	Archived bool
	// ArchivedOnly keeps only archived tasks, whatever `Archived` says;
	// completed ones stay hidden unless `Completed`.
	ArchivedOnly  bool
	Completed     bool
	CompletedOnly bool
	// WithSubTasks tri-state: nil ⇒ no filter; *true ⇒ only tasks with
	// sub-tasks (not archived ones, done ones included, as SubTasksCount
	// counts them); *false ⇒ only tasks without. With
	// [Instance.ListTasksNested] it filters the top-level rows only;
	// ignored with `ParentTask` (a sub-task has none).
	WithSubTasks *bool
	// ExcludeClosed hides closed tasks, whatever `Completed` and
	// `CompletedOnly` say: a closed task is done, so both include it
	// otherwise. Boards never show closed tasks.
	ExcludeClosed bool
	// SubTasksCompleted, with [Instance.ListTasksNested], also lists the
	// completed sub-tasks under each parent, whatever `Completed` says:
	// `Completed` then applies to the top-level rows only. A completed
	// sub-task still doesn't list its parent. Ignored by [Instance.ListTasks].
	SubTasksCompleted bool
	Order             ListTasksOrder
	OrderDesc         bool

	Limit  int32
	Offset int32
}

// ListTasks returns tasks of a project, newest first, with optional
// filters. See [ListTasksParams] for filter semantics.
func (i *Instance) ListTasks(
	ctx context.Context,
	params ListTasksParams,
	tx ...pgx.Tx,
) ([]Task, int64, error) {
	dbParams, err := selectTasksParams(params)
	if err != nil {
		return nil, 0, err
	}

	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	rows, err := q.SelectTasks(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list tasks")
		return nil, 0, db.Error(err)
	}

	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	tasks := slicesteroid.Map(rows, func(r *repository.SelectTasksRow) Task {
		return taskWithCounts(&r.Task, r.SubTasksCount, r.SubTasksDoneCount, r.CommentsCount)
	})
	if err = i.loadTasksLabels(ctx, tasks, tx...); err != nil {
		return nil, 0, err
	}
	return tasks, total, nil
}

// UpdateTask runs a partial update + emits a TaskUpdated broker
// message and a `project_activity` row (subject = task | sub_task,
// action = update). A new status may also complete or reopen the task (see
// [Instance.statusChangeEffect]). Returns the updated row.
func (i *Instance) UpdateTask(
	ctx context.Context,
	id types.IDV7,
	params UpdateTaskParams,
	tx ...pgx.Tx,
) (Task, error) {
	if params.Name != nil {
		if *params.Name == "" || len(*params.Name) > MaxTaskNameLength {
			return Task{}, ErrInvalidTaskName
		}
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Task{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	var change statusChange
	if params.Status.Set {
		if change, err = i.prepareStatusChange(ctx, q, id, params.Status); err != nil {
			return Task{}, err
		}
	}
	if err = i.prepareTaskPlanning(ctx, q, id, params, tx...); err != nil {
		return Task{}, err
	}
	assignees, err := i.lockAssignees(ctx, q, params.Assignee, id)
	if err != nil {
		return Task{}, err
	}

	dbParams := &repository.UpdateTaskParams{
		ID:             id,
		Position:       change.position,
		ClearStatus:    params.Status.Clear(),
		Status:         types.NewNullIDV7FromIDV7(params.Status.Value),
		ClearAssignee:  params.Assignee.Clear(),
		Assignee:       types.NewNullIDV7FromIDV7(params.Assignee.Value),
		ClearDueDate:   params.DueDate.Clear(),
		DueDate:        db.FromTimePTR(params.DueDate.Value),
		ClearMilestone: params.Milestone.Clear(),
		Milestone:      types.NewNullIDV7FromIDV7(params.Milestone.Value),
		ClearSprint:    params.Sprint.Clear(),
		Sprint:         db.FromInt4PTR(params.Sprint.Value),
	}
	if params.Name != nil {
		dbParams.Name = db.FromString(*params.Name)
	}
	if params.DescriptionDocument != nil {
		dbParams.DescriptionDocument = types.NewNullIDV7FromIDV7(params.DescriptionDocument)
	}

	dbParams.ViaApp, dbParams.ViaAppName = viaapp.Columns(ctx)
	row, err := q.UpdateTask(ctx, dbParams)
	if db.IsErrNotFound(err) {
		return Task{}, ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to update task")
		return Task{}, db.Error(err)
	}

	t := taskFromDB(row)
	if params.Labels != nil {
		t.Labels, err = i.setTaskLabels(ctx, tx[0], t.ID, t.Project, *params.Labels)
	} else {
		t, err = i.loadTaskLabels(ctx, t, tx...)
	}
	if err != nil {
		return Task{}, err
	}

	if t.Activity, err = i.announceTaskUpdated(
		ctx,
		tx[0],
		row.Workspace,
		t,
		params,
		change.from,
		assignees,
	); err != nil {
		return Task{}, err
	}
	if t, err = i.applyCompletion(ctx, q, tx[0], t, change.effect, params.Actor); err != nil {
		return Task{}, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Task{}, err
	}
	i.completionApplied(ctx, change.effect, t.Project)
	return t, nil
}

// BulkUpdateTasksParams carries the partial update for [Instance.BulkUpdateTasks].
//
// `Project` and at least one non-nil `TaskIDs` slice element are
// required. `Assignee` / `DueDate` are [types.Patch] like in
// [UpdateTaskParams]: unset means "no change", a nil value clears the
// column, a value sets it. `Completed` / `Archived` are tri-state:
//
//   - nil  ⇒ no change
//   - *true  ⇒ stamp the corresponding `*_at` column with NOW()
//   - *false ⇒ clear the column
//
// At least one of the four mutable fields must be set or the call
// returns [ErrNoTaskUpdates] — refusing to bump `updated_at` for a
// no-op keeps the audit trail clean.
type BulkUpdateTasksParams struct {
	Project  types.IDV7
	TaskIDs  []types.IDV7
	Assignee types.Patch[types.IDV7]
	DueDate  types.Patch[time.Time]
	// Milestone sets or clears the milestone of every task, like in
	// [UpdateTaskParams]; a batch holding a sub-task is refused with
	// [ErrMilestoneOnSubTask].
	Milestone types.Patch[types.IDV7]
	// Sprint plans every task in a sprint, or unplans them, like in
	// [UpdateTaskParams]; a batch holding a sub-task is refused with
	// [ErrSprintOnSubTask].
	Sprint    types.Patch[int32]
	Completed *bool
	Archived  *bool
	Actor     *types.IDV7
}

// BulkUpdateTasks applies a single partial-update payload across a
// set of tasks scoped to `Project`. Returns the updated rows.
//
// Task ids that don't belong to the project are silently dropped at
// the SQL layer; the caller compares len(returned) against
// len(params.TaskIDs) — if they differ, missing ids are returned via
// [TasksNotFoundError] and the transaction is rolled back so the batch
// stays atomic. The error carries the list of missing ids for the
// route layer to surface to clients.
//
// Per-task `TaskUpdated` broker events and `update` activity rows are
// emitted, mirroring the single-row PATCH path. Bulk-completing or
// bulk-archiving does NOT emit `TaskCompleted` / `TaskArchived`
// broker events — consumers wanting those specific lifecycle
// signals should drive transitions via the dedicated PUT routes.
func (i *Instance) BulkUpdateTasks(
	ctx context.Context,
	params BulkUpdateTasksParams,
	tx ...pgx.Tx,
) ([]Task, error) {
	if len(params.TaskIDs) == 0 {
		return []Task{}, nil
	}
	if !params.Assignee.Set && !params.DueDate.Set && !params.Milestone.Set && !params.Sprint.Set &&
		params.Completed == nil && params.Archived == nil {
		return nil, ErrNoTaskUpdates
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return nil, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	if err = i.validateBulkMilestone(ctx, q, params.Project, params.Milestone, tx...); err != nil {
		return nil, err
	}
	if err = i.validateBulkSprint(ctx, params.Project, params.Sprint, tx...); err != nil {
		return nil, err
	}
	cascade, err := i.bulkArchiveTargets(ctx, q, params)
	if err != nil {
		return nil, err
	}
	assignees, err := i.lockAssignees(ctx, q, params.Assignee, params.TaskIDs...)
	if err != nil {
		return nil, err
	}

	dbParams := &repository.UpdateTasksBatchParams{
		Project:        params.Project,
		Ids:            params.TaskIDs,
		ClearAssignee:  params.Assignee.Clear(),
		Assignee:       types.NewNullIDV7FromIDV7(params.Assignee.Value),
		ClearDueDate:   params.DueDate.Clear(),
		DueDate:        db.FromTimePTR(params.DueDate.Value),
		ClearMilestone: params.Milestone.Clear(),
		Milestone:      types.NewNullIDV7FromIDV7(params.Milestone.Value),
		ClearSprint:    params.Sprint.Clear(),
		Sprint:         db.FromInt4PTR(params.Sprint.Value),
	}
	if params.Completed != nil {
		dbParams.Completed = db.FromBool(*params.Completed)
	}
	if params.Archived != nil {
		dbParams.Archived = db.FromBool(*params.Archived)
	}

	dbParams.ViaApp, dbParams.ViaAppName = viaapp.Columns(ctx)
	rows, err := q.UpdateTasksBatch(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to bulk update tasks")
		return nil, db.Error(err)
	}

	if len(rows) != len(params.TaskIDs) {
		// Atomic-or-nothing: roll back the partial update and report
		// the missing ids so callers can fix the input and retry.
		return nil, TasksNotFoundError{Missing: bulkUpdateMissing(rows, params.TaskIDs)}
	}
	if err = bulkSubTaskError(params, rows); err != nil {
		// Only top-level tasks belong to milestones and sprints: roll back.
		return nil, err
	}

	tasks := slicesteroid.Map(rows, taskFromDB)
	if err = i.loadTasksLabels(ctx, tasks, tx...); err != nil {
		return nil, err
	}
	if err = i.announceBulkUpdate(ctx, tx[0], params, tasks, cascade); err != nil {
		return nil, err
	}
	// One notification for all the tasks the batch assigns.
	if err = i.notifyAssigned(ctx, tx[0], rows[0].Workspace, params.Assignee.Value, params.Actor,
		newlyAssigned(assignees, params.Assignee.Value, tasks...)...); err != nil {
		return nil, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return nil, err
	}
	// Bulk PATCH can flip `completed_at` / `archived_at`, both of
	// which feed `OpenedTasksCount` baked into the cached project
	// row. Invalidate even when only assignee / due_date changed —
	// the cost is one Redis DEL per batch, not per task.
	i.cache.Delete(ctx, getProjectIDCacheKey(params.Project))
	return tasks, nil
}

// bulkUpdateMissing returns the subset of `requested` ids that don't
// appear in `rows` — used to populate [TasksNotFoundError.Missing] when
// the bulk update came back with fewer rows than asked for.
func bulkUpdateMissing(rows []*repository.Task, requested []types.IDV7) []types.IDV7 {
	seen := make(map[types.IDV7]struct{}, len(rows))
	for _, r := range rows {
		seen[r.ID] = struct{}{}
	}
	missing := make([]types.IDV7, 0, len(requested)-len(rows))
	for _, id := range requested {
		if _, ok := seen[id]; !ok {
			missing = append(missing, id)
		}
	}
	return missing
}

// SetTaskCompleted toggles a task's completion state and emits the
// TaskCompleted broker event + a project activity (action = complete).
func (i *Instance) SetTaskCompleted(
	ctx context.Context,
	id types.IDV7,
	completed bool,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Task, error) {
	return i.toggleTaskFlag(ctx, id, completed, actor, taskFlagCompleted, toggleOptions{}, tx...)
}

// SetTaskClosed closes a task, done without being completed, or reopens a
// closed one, and emits the TaskCompleted broker event (`Closed` set) + a
// project activity (action = close, detailed `reopened` for a reopening).
// Closing is allowed whatever the task's status and state: a completed
// task becomes closed. Reopening a task that is not closed changes
// nothing and announces nothing. The status is kept either way, as
// [Instance.SetTaskCompleted] keeps it.
func (i *Instance) SetTaskClosed(
	ctx context.Context,
	id types.IDV7,
	closed bool,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Task, error) {
	return i.toggleTaskFlag(ctx, id, closed, actor, taskFlagClosed, toggleOptions{}, tx...)
}

// CloseTaskWithSubTasks closes a task and, for a top-level task, its open
// sub-tasks, in one transaction, as [Instance.CompleteTaskWithSubTasks]
// completes them.
func (i *Instance) CloseTaskWithSubTasks(
	ctx context.Context,
	id types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Task, error) {
	return i.toggleTaskFlag(ctx, id, true, actor, taskFlagClosed, toggleOptions{withSubTasks: true}, tx...)
}

// SetTaskArchived toggles a task's archived state and emits the
// TaskArchived broker event + a project activity (action = archive).
//
// Archiving a top-level task archives its sub-tasks with it, completed ones
// included, at the same `archived_at`; unarchiving it brings back those
// archived with it, not those archived on their own before. Each sub-task
// gets its own event and activity.
func (i *Instance) SetTaskArchived(
	ctx context.Context,
	id types.IDV7,
	archived bool,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Task, error) {
	return i.toggleTaskFlag(ctx, id, archived, actor, taskFlagArchived, toggleOptions{}, tx...)
}

// CompleteTaskWithSubTasks completes a task and, for a top-level task, its
// open sub-tasks, in one transaction: each with its own event and activity,
// as [Instance.SetTaskCompleted] gives them. The parent is not announced
// once per sub-task: its own events cover them.
func (i *Instance) CompleteTaskWithSubTasks(
	ctx context.Context,
	id types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) (Task, error) {
	return i.toggleTaskFlag(ctx, id, true, actor, taskFlagCompleted, toggleOptions{withSubTasks: true}, tx...)
}

// DeleteTask drops a task (and via FK CASCADE its sub-tasks).
// Emits TaskDeleted + a project activity (action = delete).
//
// Each sub-task the delete cascades to emits its own TaskDeleted (so the
// to-dos linked to it learn it is gone) but no activity: the parent's
// delete activity covers them. Deleting a sub-task also tells clients
// its parent changed (its counts did).
func (i *Instance) DeleteTask(
	ctx context.Context,
	id types.IDV7,
	actor *types.IDV7,
	tx ...pgx.Tx,
) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	t, err := i.lockTask(ctx, q, id)
	if err != nil {
		return err
	}

	// The sub-tasks the delete cascades to, announced one by one below.
	var subTasks []types.IDV7
	if !t.IsSubTask() {
		if subTasks, err = q.SelectSubTaskIDs(ctx, types.NewNullIDV7FromIDV7(&t.ID)); err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to list the sub-tasks of a deleted task")
			return db.Error(err)
		}
	}
	if err = q.DeleteTask(ctx, id); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete task")
		return db.Error(err)
	}
	// Close the gap the task leaves in its ordering group. Sub-tasks of
	// a deleted parent go with it (FK cascade), and their group with them.
	if err = i.shiftGroup(ctx, q, t.Project, groupOf(t.ParentTask, t.Status), t.Position+1, -1, nil); err != nil {
		return err
	}

	if err = i.publishTaskDeleted(ctx, tx[0], t); err != nil {
		return err
	}
	if err = i.publishCascadedDeletes(ctx, tx[0], t, subTasks); err != nil {
		return err
	}
	if err = i.publishParentUpdated(ctx, tx[0], t); err != nil {
		return err
	}
	if err = i.recordTaskActivity(ctx, tx[0], t, repository.ProjectActivityActionDelete, actor, nil); err != nil {
		return err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return err
	}
	// Deleting a task (opened or not) shifts the count, and FK-cascaded
	// sub-tasks may further reduce it. Invalidate so the next Get
	// reflects the post-delete reality.
	i.cache.Delete(ctx, getProjectIDCacheKey(t.Project))
	return nil
}

type taskFlag int

const (
	taskFlagCompleted taskFlag = iota
	taskFlagArchived
	taskFlagClosed
)

// toggleOptions are how [Instance.toggleTaskFlag] reaches sub-tasks.
type toggleOptions struct {
	// withSubTasks also completes (or closes) the open sub-tasks of a
	// top-level task.
	withSubTasks bool
	// cascaded marks a sub-task toggled with its parent: it reaches no
	// sub-task, and does not announce its parent, whose own events cover it.
	cascaded bool
}

// toggleTaskFlag sets or clears a task's completion, closing or archiving, with its
// events and activity, then does the same, in the same transaction, to the
// sub-tasks it reaches ([Instance.cascadeTargets]).
func (i *Instance) toggleTaskFlag(
	ctx context.Context,
	id types.IDV7,
	on bool,
	actor *types.IDV7,
	flag taskFlag,
	opts toggleOptions,
	tx ...pgx.Tx,
) (Task, error) {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return Task{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	before, err := q.SelectTaskFlags(ctx, id)
	if db.IsErrNotFound(err) {
		return Task{}, ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read task flags")
		return Task{}, db.Error(err)
	}
	if flag == taskFlagClosed && !on && !before.Closed {
		// Reopening a task that is not closed: nothing to do.
		return i.unchangedTask(ctx, id, &ownTx, tx...)
	}
	subTasks, err := i.cascadeTargets(ctx, q, id, on, flag, opts)
	if err != nil {
		return Task{}, err
	}
	t, err := i.setTaskFlag(ctx, q, id, on, flag, tx...)
	if err != nil {
		return Task{}, err
	}
	if t.Activity, err = i.announceTaskFlag(ctx, tx[0], t, on, flag, actor, !opts.cascaded); err != nil {
		return Task{}, err
	}
	for _, sub := range subTasks {
		if _, err = i.toggleTaskFlag(ctx, sub, on, actor, flag, toggleOptions{cascaded: true}, tx[0]); err != nil {
			return Task{}, err
		}
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return Task{}, err
	}
	countToggle(on, flag, before)
	// Toggling any flag shifts the opened-tasks count baked into
	// the cached project row.
	i.cache.Delete(ctx, getProjectIDCacheKey(t.Project))
	return t, nil
}

// unchangedTask returns task `id` a toggle leaves as it is, committing the
// transaction when it owns it.
func (i *Instance) unchangedTask(ctx context.Context, id types.IDV7, ownTx *pgx.Tx, tx ...pgx.Tx) (Task, error) {
	t, err := i.GetTask(ctx, id, tx...)
	if err != nil {
		return Task{}, err
	}
	if err = db.CommitIfOwned(ctx, ownTx); err != nil {
		return Task{}, err
	}
	return t, nil
}

// countToggle counts a flag set on a task that did not have it.
func countToggle(on bool, flag taskFlag, before *repository.SelectTaskFlagsRow) {
	switch {
	case on && flag == taskFlagCompleted && (!before.Completed || before.Closed):
		TasksCompletedTotal.Inc()
	case on && flag == taskFlagClosed && !before.Closed:
		TasksClosedTotal.Inc()
	case on && flag == taskFlagArchived && !before.Archived:
		TasksArchivedTotal.Inc()
	}
}

// cascadeTargets returns the sub-tasks a toggle of task `id` reaches, read
// before it: archiving a task archives its sub-tasks not archived yet, and
// those archived with it before (re-stamped with it, so that unarchiving
// it still finds them); unarchiving it brings back those archived with it;
// completing (or closing) it with its sub-tasks completes (or closes) the
// open ones. None for a
// sub-task, which has no sub-tasks, or a cascaded toggle.
func (i *Instance) cascadeTargets(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	on bool,
	flag taskFlag,
	opts toggleOptions,
) ([]types.IDV7, error) {
	if opts.cascaded {
		return nil, nil
	}
	parent := types.NewNullIDV7FromIDV7(&id)
	var (
		ids []types.IDV7
		err error
	)
	switch {
	case flag == taskFlagArchived && on:
		if ids, err = q.SelectUnarchivedSubTaskIDs(ctx, parent); err == nil {
			var with []types.IDV7
			with, err = q.SelectSubTaskIDsArchivedWith(ctx, parent)
			ids = append(ids, with...)
		}
	case flag == taskFlagArchived:
		ids, err = q.SelectSubTaskIDsArchivedWith(ctx, parent)
	case on && opts.withSubTasks:
		ids, err = q.SelectOpenSubTaskIDs(ctx, parent)
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list the sub-tasks a toggle reaches")
		return nil, db.Error(err)
	}
	return ids, nil
}

// setTaskFlag stores a task's completion, closing or archiving; returns the task
// with its labels.
func (i *Instance) setTaskFlag(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	on bool,
	flag taskFlag,
	tx ...pgx.Tx,
) (Task, error) {
	var (
		row *repository.Task
		err error
	)
	app, appName := viaapp.Columns(ctx)
	switch flag {
	case taskFlagCompleted:
		row, err = q.SetTaskCompleted(ctx, &repository.SetTaskCompletedParams{
			ID: id, Column2: on, ViaApp: app, ViaAppName: appName,
		})
	case taskFlagClosed:
		row, err = q.SetTaskClosed(ctx, &repository.SetTaskClosedParams{
			ID: id, Closed: on, ViaApp: app, ViaAppName: appName,
		})
	case taskFlagArchived:
		row, err = q.SetTaskArchived(ctx, &repository.SetTaskArchivedParams{
			ID: id, Column2: on, ViaApp: app, ViaAppName: appName,
		})
	}
	if db.IsErrNotFound(err) {
		return Task{}, ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to toggle task flag")
		return Task{}, db.Error(err)
	}
	return i.loadTaskLabels(ctx, taskFromDB(row), tx...)
}

// announceTaskFlag publishes the events of a toggled flag and records its
// activity, whose id it returns; `parent` also announces a sub-task's
// parent.
func (i *Instance) announceTaskFlag(
	ctx context.Context,
	tx pgx.Tx,
	t Task,
	on bool,
	flag taskFlag,
	actor *types.IDV7,
	parent bool,
) (types.NullIDV7, error) {
	switch flag {
	case taskFlagCompleted:
		if err := i.publishTaskCompleted(ctx, tx, t, on, parent); err != nil {
			return types.NullIDV7{}, err
		}
		return i.recordTaskActivityID(
			ctx,
			tx,
			t,
			repository.ProjectActivityActionComplete,
			actor,
			completionDetails(on),
		)
	case taskFlagClosed:
		if err := i.publishTaskClosed(ctx, tx, t, on, parent); err != nil {
			return types.NullIDV7{}, err
		}
		return i.recordTaskActivityID(ctx, tx, t, repository.ProjectActivityActionClose, actor, completionDetails(on))
	case taskFlagArchived:
	}
	if err := i.publishTaskArchived(ctx, tx, t, on, parent); err != nil {
		return types.NullIDV7{}, err
	}
	return i.recordTaskActivityID(ctx, tx, t, repository.ProjectActivityActionArchive, actor, archivingDetails(on))
}

// recordTaskActivity emits a project_activity row for a task event.
// Skipped when actor is nil — same convention as
// `recordMemberActivity` (the activity table requires non-null
// `user`, and an "unknown actor" feed entry is not useful).
//
// Subject is `sub_task` when the task carries a parent, otherwise `task`.
// `details` is the optional discriminator (see the `activityDetail*`
// constants); pass nil for self-describing actions.
func (i *Instance) recordTaskActivity(
	ctx context.Context,
	tx pgx.Tx,
	t Task,
	action repository.ProjectActivityAction,
	actor *types.IDV7,
	details *string,
) error {
	_, err := i.recordTaskActivityID(ctx, tx, t, action, actor, details)
	return err
}

// recordTaskActivityID is [Instance.recordTaskActivity] returning the id
// of the activity recorded; zero when skipped.
func (i *Instance) recordTaskActivityID(
	ctx context.Context,
	tx pgx.Tx,
	t Task,
	action repository.ProjectActivityAction,
	actor *types.IDV7,
	details *string,
) (types.NullIDV7, error) {
	if actor == nil {
		return types.NullIDV7{}, nil
	}
	a, err := i.RecordActivity(ctx, taskActivityParams(t, action, *actor, details), tx)
	if err != nil {
		return types.NullIDV7{}, fmt.Errorf("failed to record task activity: %w", err)
	}
	return types.NewNullIDV7FromIDV7(&a.ID), nil
}

// taskActivityParams is the activity of `actor` on task `t`, whose
// subject is `sub_task` for a sub-task.
func taskActivityParams(
	t Task,
	action repository.ProjectActivityAction,
	actor types.IDV7,
	details *string,
) RecordActivityParams {
	subject := repository.ProjectActivitySubjectTask
	if t.IsSubTask() {
		subject = repository.ProjectActivitySubjectSubTask
	}
	return RecordActivityParams{
		User:      actor,
		Project:   t.Project,
		Subject:   subject,
		SubjectID: t.ID,
		Action:    action,
		Details:   details,
	}
}

// recordTaskUpdateActivities emits one `update` project_activity row
// per tracked field in `details` (status / due_date / assignee). When
// `details` is empty, falls back to a single generic `update` activity
// with no discriminator — that catch-all covers changes to fields
// without a dedicated detail (name, description_document). Returns the
// id of the status activity, zero without one; that activity records
// the status left, `statusFrom` (zero for todo), and the task's.
//
// Skipped wholesale when actor is nil, matching [recordTaskActivity].
func (i *Instance) recordTaskUpdateActivities(
	ctx context.Context,
	tx pgx.Tx,
	t Task,
	details []string,
	statusFrom types.NullIDV7,
	actor *types.IDV7,
) (types.NullIDV7, error) {
	if actor == nil {
		return types.NullIDV7{}, nil
	}
	if len(details) == 0 {
		return types.NullIDV7{}, i.recordTaskActivity(ctx, tx, t, repository.ProjectActivityActionUpdate, actor, nil)
	}
	var status types.NullIDV7
	for _, d := range details {
		if d != activityDetailStatus {
			if _, err := i.recordTaskActivityID(ctx, tx, t, repository.ProjectActivityActionUpdate, actor,
				new(d)); err != nil {
				return types.NullIDV7{}, err
			}
			continue
		}
		params := taskActivityParams(t, repository.ProjectActivityActionUpdate, *actor, new(d))
		params.StatusFrom, params.StatusTo = statusFrom, t.Status
		a, err := i.RecordActivity(ctx, params, tx)
		if err != nil {
			return types.NullIDV7{}, fmt.Errorf("failed to record task activity: %w", err)
		}
		status = types.NewNullIDV7FromIDV7(&a.ID)
	}
	return status, nil
}

// taskUpdateDetails returns the per-field detail strings for the
// tracked columns set in an [UpdateTaskParams] payload; the status only
// when it changed. The order is stable (status → due_date → assignee) so
// activity rows land in a predictable sequence when several columns
// change in one PATCH.
func taskUpdateDetails(params UpdateTaskParams, statusChanged bool) []string {
	var out []string
	if statusChanged {
		out = append(out, activityDetailStatus)
	}
	if params.DueDate.Set {
		out = append(out, activityDetailDueDate)
	}
	if params.Assignee.Set {
		out = append(out, activityDetailAssignee)
	}
	if params.Milestone.Set {
		out = append(out, activityDetailMilestone)
	}
	if params.Sprint.Set {
		out = append(out, activityDetailSprint)
	}
	if params.Labels != nil {
		out = append(out, activityDetailLabels)
	}
	return out
}

// bulkUpdateDetails is the [BulkUpdateTasksParams] equivalent of
// [taskUpdateDetails]. Only `Assignee` / `DueDate` have detail
// discriminators in the bulk payload — `Completed` / `Archived` are
// covered by the generic update fallback (the dedicated PUT routes are
// where lifecycle-specific actions belong).
func bulkUpdateDetails(params BulkUpdateTasksParams) []string {
	var out []string
	if params.DueDate.Set {
		out = append(out, activityDetailDueDate)
	}
	if params.Assignee.Set {
		out = append(out, activityDetailAssignee)
	}
	if params.Milestone.Set {
		out = append(out, activityDetailMilestone)
	}
	if params.Sprint.Set {
		out = append(out, activityDetailSprint)
	}
	return out
}

// announceTaskCreated publishes the events of a new task, records its
// activity and notifies its assignee.
func (i *Instance) announceTaskCreated(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	t Task,
	params CreateTaskParams,
) error {
	if err := i.publishTaskCreated(ctx, tx, t); err != nil {
		return err
	}
	if err := i.recordTaskActivity(ctx, tx, t, repository.ProjectActivityActionCreate, params.Actor, nil); err != nil {
		return err
	}
	return i.notifyAssigned(ctx, tx, workspace, params.Assignee, params.Actor, t)
}

// announceTaskUpdated publishes the events of an updated task, records its
// activities and notifies a new assignee, from who had it before
// (`assignees`, see [Instance.lockAssignees]). `statusFrom` is the status
// it left, nil when it kept its own. Returns the status activity.
func (i *Instance) announceTaskUpdated(
	ctx context.Context,
	tx pgx.Tx,
	workspace types.IDV7,
	t Task,
	params UpdateTaskParams,
	statusFrom *types.NullIDV7,
	assignees map[types.IDV7]types.NullIDV7,
) (types.NullIDV7, error) {
	if err := i.publishTaskUpdated(ctx, tx, t); err != nil {
		return types.NullIDV7{}, err
	}
	from := types.NullIDV7{}
	if statusFrom != nil {
		from = *statusFrom
	}
	activity, err := i.recordTaskUpdateActivities(ctx, tx, t,
		taskUpdateDetails(params, statusFrom != nil), from, params.Actor)
	if err != nil {
		return types.NullIDV7{}, err
	}
	return activity, i.notifyAssigned(ctx, tx, workspace, params.Assignee.Value, params.Actor,
		newlyAssigned(assignees, params.Assignee.Value, t)...)
}

func (i *Instance) publishTaskCreated(ctx context.Context, tx pgx.Tx, t Task) error {
	msg := messages.NewTaskCreated(t.ID, t.Project, t.ParentTask)
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish task created message: %w", err)
	}
	if err := i.publishEvent(ctx, tx, t.Project, EventTaskCreated, taskEventData(t)); err != nil {
		return err
	}
	return i.publishParentUpdated(ctx, tx, t)
}

// bulkArchiveTargets returns the sub-tasks a bulk archiving or unarchiving
// reaches, as [Instance.SetTaskArchived] would for each task, read before
// it; those of the batch itself left out.
func (i *Instance) bulkArchiveTargets(
	ctx context.Context,
	q repository.TXQuerier,
	params BulkUpdateTasksParams,
) ([]types.IDV7, error) {
	if params.Archived == nil {
		return nil, nil
	}
	var out []types.IDV7
	for _, id := range params.TaskIDs {
		ids, err := i.cascadeTargets(ctx, q, id, *params.Archived, taskFlagArchived, toggleOptions{})
		if err != nil {
			return nil, err
		}
		for _, sub := range ids {
			if !slices.Contains(params.TaskIDs, sub) && !slices.Contains(out, sub) {
				out = append(out, sub)
			}
		}
	}
	return out, nil
}

// announceBulkUpdate publishes the events and records the activities of
// the tasks a bulk update changed; when it completed or archived them, the
// parents of the sub-tasks among them changed too. Then it archives or
// unarchives the sub-tasks `cascade` (see [Instance.bulkArchiveTargets])
// with their parents.
func (i *Instance) announceBulkUpdate(
	ctx context.Context,
	tx pgx.Tx,
	params BulkUpdateTasksParams,
	tasks []Task,
	cascade []types.IDV7,
) error {
	details := bulkUpdateDetails(params)
	for _, t := range tasks {
		if err := i.publishTaskUpdated(ctx, tx, t); err != nil {
			return err
		}
		if _, err := i.recordTaskUpdateActivities(ctx, tx, t, details, types.NullIDV7{}, params.Actor); err != nil {
			return err
		}
	}
	if params.Completed == nil && params.Archived == nil {
		return nil
	}
	if err := i.publishParentsUpdated(ctx, tx, tasks); err != nil {
		return err
	}
	for _, sub := range cascade {
		if _, err := i.toggleTaskFlag(ctx, sub, *params.Archived, params.Actor, taskFlagArchived,
			toggleOptions{cascaded: true}, tx); err != nil {
			return err
		}
	}
	return nil
}

func (i *Instance) publishTaskUpdated(ctx context.Context, tx pgx.Tx, t Task) error {
	msg := messages.NewTaskUpdated(t.ID, t.Project)
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish task updated message: %w", err)
	}
	return i.publishEvent(ctx, tx, t.Project, EventTaskUpdated, taskEventData(t))
}

func (i *Instance) publishTaskDeleted(ctx context.Context, tx pgx.Tx, t Task) error {
	msg := messages.NewTaskDeleted(t.ID, t.Project)
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish task deleted message: %w", err)
	}
	return i.publishEvent(ctx, tx, t.Project, EventTaskDeleted, taskEventData(t))
}

// publishTaskCompleted announces a task completed or reopened; `parent`
// also announces a sub-task's parent, whose counts changed.
func (i *Instance) publishTaskCompleted(ctx context.Context, tx pgx.Tx, t Task, completed, parent bool) error {
	return i.publishTaskDone(ctx, tx, t, messages.NewTaskCompleted(t.ID, t.Project, completed), parent)
}

// publishTaskClosed announces a task closed or a closed task reopened;
// `parent` also announces a sub-task's parent, whose counts changed.
func (i *Instance) publishTaskClosed(ctx context.Context, tx pgx.Tx, t Task, closed, parent bool) error {
	return i.publishTaskDone(ctx, tx, t, messages.NewTaskClosed(t.ID, t.Project, closed), parent)
}

// publishTaskDone publishes `msg`, a TaskCompleted, with the task's live
// update; `parent` also announces a sub-task's parent.
func (i *Instance) publishTaskDone(ctx context.Context, tx pgx.Tx, t Task, msg messages.Message, parent bool) error {
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish task completed message: %w", err)
	}
	if err := i.publishEvent(ctx, tx, t.Project, EventTaskUpdated, taskEventData(t)); err != nil {
		return err
	}
	if !parent {
		return nil
	}
	return i.publishParentUpdated(ctx, tx, t)
}

// publishTaskArchived announces a task archived or unarchived; `parent`
// also announces a sub-task's parent, whose counts changed.
func (i *Instance) publishTaskArchived(ctx context.Context, tx pgx.Tx, t Task, archived, parent bool) error {
	msg := messages.NewTaskArchived(t.ID, t.Project, archived)
	if _, err := i.broker.Publish(ctx, broker.ChannelNormal, msg, broker.WithTX(tx)); err != nil {
		return fmt.Errorf("failed to publish task archived message: %w", err)
	}
	if err := i.publishEvent(ctx, tx, t.Project, EventTaskUpdated, taskEventData(t)); err != nil {
		return err
	}
	if !parent {
		return nil
	}
	return i.publishParentUpdated(ctx, tx, t)
}

// statusChange is what an [Instance.UpdateTask] setting or clearing the
// status does: `position` is the task's new position, invalid when it
// keeps its place; `from` the status it leaves (zero for todo), nil when
// it keeps its own; `effect` what the new status does to its completion.
type statusChange struct {
	position pgtype.Int4
	from     *types.NullIDV7
	effect   completionEffect
}

// prepareStatusChange runs before an [Instance.UpdateTask] that sets or
// clears the status. It locks the task's project, validates a new
// status (clearing back to todo is always allowed), and when a
// top-level task changes column, closes its gap in the old column and
// makes room on top of the new one: its new position is then 0. A
// sub-task keeps its place, its order does not depend on its status.
func (i *Instance) prepareStatusChange(
	ctx context.Context,
	q repository.TXQuerier,
	id types.IDV7,
	status types.Patch[types.IDV7],
) (statusChange, error) {
	t, err := i.lockTask(ctx, q, id)
	if err != nil {
		return statusChange{}, err
	}
	completes := false
	if status.Value != nil {
		if completes, err = i.validateStatusTransition(ctx, q, t.Project, t.Status.IDV7, *status.Value); err != nil {
			return statusChange{}, err
		}
	}
	newStatus := types.NewNullIDV7FromIDV7(status.Value)
	if sameNullID(t.Status, newStatus) {
		return statusChange{}, nil
	}
	change := statusChange{from: &t.Status}
	if change.effect, err = i.statusChangeEffect(ctx, q, t, newStatus, completes); err != nil {
		return statusChange{}, err
	}
	if t.IsSubTask() {
		return change, nil
	}
	if err = i.shiftGroup(ctx, q, t.Project, groupOf(t.ParentTask, t.Status), t.Position+1, -1, &t.ID); err != nil {
		return statusChange{}, err
	}
	if err = i.shiftGroup(ctx, q, t.Project, groupOf(t.ParentTask, newStatus), 0, 1, &t.ID); err != nil {
		return statusChange{}, err
	}
	change.position = db.FromInt4(0)
	return change, nil
}

// validateStatusTransition verifies that `target` (when non-zero) is
// a status of `project`. The flow-control checks (`from_todo`,
// `after_statuses`) are intentionally NOT enforced server-side —
// any status transition is accepted; the frontend owns the policy
// for what flow makes sense to a user. `current` is unused but kept
// in the signature so callers don't have to be rewritten.
//
// Rules:
//
//   - target zero (back to todo) → always allowed.
//   - current == target          → no transition, allowed (no-op).
//   - target's project must match `project` (cross-project status
//     references look like "not found" rather than leaking project
//     boundaries).
//
// It returns whether `target` completes the tasks that reach it, false
// when there is no transition.
func (i *Instance) validateStatusTransition(
	ctx context.Context,
	q repository.TXQuerier,
	project, current, target types.IDV7,
) (bool, error) {
	if target.Zero() {
		return false, nil
	}
	if !current.Zero() && current == target {
		return false, nil
	}

	// A status of the project's set: its own, or its group's while it
	// inherits them.
	row, err := q.SelectTaskStatusOfProject(ctx, &repository.SelectTaskStatusOfProjectParams{
		Project: project, ID: target,
	})
	if db.IsErrNotFound(err) {
		// Hide cross-project / unknown target as plain "not found" so
		// callers can't probe other projects' status ids.
		return false, ErrNoSuchTaskStatus
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to load target task status for project check")
		return false, db.Error(err)
	}
	return row.Completes, nil
}

// validateTaskParent loads the parent task (when set), checks it
// belongs to the same project, and refuses two-level nesting. Pulled
// out of CreateTask to keep its cognitive complexity below the linter
// threshold without losing the per-condition error mapping.
func (i *Instance) validateTaskParent(
	ctx context.Context,
	q repository.TXQuerier,
	parentID *types.IDV7,
	project types.IDV7,
) error {
	if parentID == nil {
		return nil
	}
	parent, err := q.SelectTaskByID(ctx, *parentID)
	if db.IsErrNotFound(err) {
		return ErrNoSuchTask
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read parent task")
		return db.Error(err)
	}
	if parent.Task.Project != project {
		return ErrParentTaskMismatch
	}
	if parent.Task.ParentTask.Valid {
		return fmt.Errorf("%w: %s", ErrSubTaskNesting, parent.Task.ID.String())
	}
	return nil
}

// taskFromDB converts a task row. It is the single row → [Task]
// conversion: SELECT rows embed the task (see [taskWithSubTasks]).
func taskFromDB(r *repository.Task) Task {
	return Task{
		ID:                  r.ID,
		Number:              r.Number,
		Project:             r.Project,
		ParentTask:          r.ParentTask,
		Name:                r.Name,
		DescriptionDocument: r.DescriptionDocument,
		Assignee:            r.Assignee,
		Status:              r.Status,
		Milestone:           r.Milestone,
		Sprint:              db.ToInt4PTR(r.Sprint),
		DueDate:             db.ToTimePTR(r.DueDate),
		CompletedAt:         db.ToTimePTR(r.CompletedAt),
		Closed:              r.Closed,
		ArchivedAt:          db.ToTimePTR(r.ArchivedAt),
		CreatedBy:           r.CreatedBy,
		CreatedAt:           r.CreatedAt,
		Position:            r.Position,
		UpdatedAt:           r.UpdatedAt,
		CreatedViaApp:       viaapp.FromColumns(r.CreatedViaApp, r.CreatedViaAppName),
		UpdatedViaApp:       viaapp.FromColumns(r.UpdatedViaApp, r.UpdatedViaAppName),
	}
}

// taskWithCounts converts a task row read by a SELECT (SelectTaskByID,
// SelectTasks, SelectTaskByNumber embed the row with sqlc.embed) along
// with its `sub_tasks_count`, `sub_tasks_done_count` and `comments_count`.
// Mutation queries return a plain `*repository.Task` and go through
// `taskFromDB`, which leaves the counts at zero: [Instance.TaskFamily]
// reads them afterwards.
func taskWithCounts(r *repository.Task, subTasksCount, subTasksDoneCount, commentsCount int64) Task {
	t := taskFromDB(r)
	t.SubTasksCount = subTasksCount
	t.SubTasksDoneCount = subTasksDoneCount
	t.CommentsCount = commentsCount
	return t
}

// selectTasksParams maps the filters of a task listing onto the query's
// arguments.
func selectTasksParams(params ListTasksParams) (*repository.SelectTasksParams, error) {
	dbParams := &repository.SelectTasksParams{
		Project: params.Project,
		Limit:   params.Limit,
		Offset:  params.Offset,
	}
	if params.ParentTask != nil {
		dbParams.ParentTask = types.NewNullIDV7FromIDV7(params.ParentTask)
	}
	dbParams.TopLevelOnly = setFlag(params.TopLevelOnly)
	dbParams.Name, dbParams.Number = taskSearch(params.Name)
	if len(params.Assignee) > 0 {
		dbParams.Assignee = params.Assignee
	}
	if params.Assigned != nil {
		dbParams.Assigned = db.FromBool(*params.Assigned)
	}
	if len(params.Status) > 0 {
		dbParams.Status = params.Status
	}
	if params.WithStatus != nil {
		dbParams.WithStatus = db.FromBool(*params.WithStatus)
	}
	if params.WithDue != nil {
		dbParams.WithDue = db.FromBool(*params.WithDue)
	}
	if params.DueAfter != nil {
		dbParams.DueAfter = db.FromTime(*params.DueAfter)
	}
	if params.DueBefore != nil {
		dbParams.DueBefore = db.FromTime(*params.DueBefore)
	}
	dbParams.Archived = setFlag(params.Archived)
	dbParams.ArchivedOnly = setFlag(params.ArchivedOnly)
	if params.ParentTask == nil {
		dbParams.WithSubTasks = db.FromBoolPTR(params.WithSubTasks)
	}
	dbParams.Completed = setFlag(params.Completed)
	dbParams.CompletedOnly = setFlag(params.CompletedOnly)
	dbParams.ExcludeClosed = setFlag(params.ExcludeClosed)
	if len(params.Milestone) > 0 {
		dbParams.Milestone = params.Milestone
	}
	dbParams.WithMilestone = db.FromBoolPTR(params.WithMilestone)
	if len(params.Sprint) > 0 {
		dbParams.Sprint = params.Sprint
	}
	dbParams.WithSprint = db.FromBoolPTR(params.WithSprint)
	if params.Labels != nil {
		raw, err := json.Marshal(params.Labels)
		if err != nil {
			return nil, err
		}
		dbParams.Labels = raw
		dbParams.LabelValues, dbParams.LabelCategories = labels.PrefilterArgs(params.Labels)
	}
	if params.Order != "" && params.Order != OrderTasksCreated {
		dbParams.Order = db.FromString(string(params.Order))
	}
	if params.OrderDesc {
		dbParams.Desc = db.FromBool(true)
	}
	return dbParams, nil
}

// setFlag is a filter flag of a task listing: TRUE when set, else NULL
// (no filter).
func setFlag(on bool) pgtype.Bool {
	if !on {
		return db.FromBoolPTR(nil)
	}
	return db.FromBool(true)
}
