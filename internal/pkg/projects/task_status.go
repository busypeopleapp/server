package projects

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

var (
	// ErrNoSuchTaskStatus is returned when a requested task status does not exist.
	ErrNoSuchTaskStatus = errors.New("no such task status")
	// ErrUsedStatusName is returned when a status name collides with an
	// existing status in the same project (UNIQUE INDEX
	// `tasks_statuses_project_name_unique`).
	ErrUsedStatusName = errors.New("status name already used in this project")
	// ErrInvalidStatusName is returned when a status name is empty or
	// exceeds [MaxStatusNameLength].
	ErrInvalidStatusName = errors.New("invalid status name")
	// ErrUnreachableStatus is returned when a Create/Update would
	// produce a status that nothing can transition into — neither
	// `from_todo == TRUE` nor any populated `after_statuses`. Such a
	// status would sit in the project's status set forever without
	// anything ever moving to it; the domain layer rejects it at write
	// time so the misconfiguration surfaces immediately.
	ErrUnreachableStatus = errors.New("status is unreachable: must allow from-todo or list at least one after_status")
	// ErrInvalidStatusReference is returned when an entry in
	// `after_statuses` does not resolve to an existing status in the
	// same project, OR is a self-reference (the status's own id).
	ErrInvalidStatusReference = errors.New("after_statuses contains an id that is not a status of this project")
	// ErrTaskStatusInUse is returned when a delete is attempted while
	// the status is still set on at least one task. The REST layer
	// surfaces this as a 409 with the offending count so the UI can
	// prompt the user to migrate tasks first.
	ErrTaskStatusInUse = errors.New("status is still used by tasks")
	// ErrTaskStatusReferenced is returned when a delete is attempted
	// while another status's `after_statuses` still names this id.
	// Same 409-with-count surfacing as ErrTaskStatusInUse.
	ErrTaskStatusReferenced = errors.New("status is referenced by another status's after_statuses")
	// ErrTaskStatusManagedByGroup is returned, as an [*InheritedError]
	// naming the group, when a project's status routes reach a status of
	// its group, or create a status in a project that inherits its group's.
	ErrTaskStatusManagedByGroup = errors.New("task status managed by the project group")
)

const (
	// MaxStatusNameLength is the application-level limit for a status
	// name. PG enforces only NOT NULL via the schema; the validator is
	// here so the REST layer can reject before the SQL round-trip.
	MaxStatusNameLength = 64
)

// TaskStatus is a flat read-model for the `tasks_statuses` row.
//
// `Color` is exposed as a plain string with empty meaning "no color"
// — the underlying column is nullable but the domain layer flattens
// that since callers don't need to distinguish NULL vs "".
//
// `AfterStatuses` is the (possibly empty) list of status ids that may
// transition INTO this one; combined with `FromTodo` it defines the
// project's status flow. See `Instance.validateStatusTransition` for
// how the rules apply at PATCH-task time.
//
// `VisualEditorX` / `VisualEditorY` carry the optional 2D position
// used by the visual flow editor to lay this status node out on its
// canvas. Both are pointers because the underlying columns are
// nullable: a status with no recorded position falls back to the
// editor's default placement.
type TaskStatus struct {
	ID types.IDV7
	// Project is the project of a project's status, zero for a group's.
	Project types.IDV7
	// Group is the project group of a group's status, invalid for a
	// project's: the group's projects that inherit its statuses use it.
	Group         types.NullIDV7
	Name          string
	Color         string
	FromTodo      bool
	AfterStatuses []types.IDV7
	VisualEditorX *float64
	VisualEditorY *float64
	// Completes tells a task reaching the status is completed, and
	// reopened when it leaves it for one that does not complete.
	Completes bool
	// OpenTasks is how many tasks in the status are open, only set by the
	// [Instance.UpdateTaskStatus] that turns Completes on: they stay open.
	OpenTasks *int64
	CreatedAt time.Time
	UpdatedAt time.Time
}

// CreateTaskStatusParams carries the fields for creating a task status.
//
// `FromTodo` flags whether a task with no status (the implicit "todo"
// state) may transition into this one. `AfterStatuses` is the list of
// statuses that must precede this one to allow the transition.
//
// At least one of (`FromTodo == true`, `AfterStatuses` non-empty) must
// hold; otherwise the create is rejected with [ErrUnreachableStatus].
//
// `VisualEditorX` / `VisualEditorY` are optional canvas coordinates
// for the visual flow editor — nil leaves the column NULL and lets
// the editor pick a default placement.
type CreateTaskStatusParams struct {
	// Project is the project of the status, unless Group is set: then the
	// status is the group's.
	Project       types.IDV7
	Group         *types.IDV7
	Name          string
	Color         string // empty → NULL in the column.
	FromTodo      bool
	AfterStatuses []types.IDV7
	VisualEditorX *float64
	VisualEditorY *float64
	// Completes makes the status complete the tasks that reach it.
	Completes bool
}

// UpdateTaskStatusParams is a partial update — every field is a
// pointer so callers can omit (no change). For `AfterStatuses`, a nil
// pointer is "no change" while `*[]` (a non-nil pointer to an empty
// slice) clears the list.
//
// The same reachability rule as Create applies post-merge: after
// applying the (partial) update, the resulting (`FromTodo`,
// `AfterStatuses`) pair must produce a reachable status.
//
// `VisualEditorX` / `VisualEditorY` follow the partial-update pattern
// — nil means "no change". They cannot be cleared back to NULL via
// this method (the visual editor always sets both coordinates when
// arranging nodes); clearing would require a dedicated endpoint.
type UpdateTaskStatusParams struct {
	Name          *string
	Color         *string
	FromTodo      *bool
	AfterStatuses *[]types.IDV7
	VisualEditorX *float64
	VisualEditorY *float64
	// Completes applies to the tasks that change status from then on:
	// those already in the status stay as they are.
	Completes *bool
}

// CreateTaskStatus inserts a new status. Validates the flow shape
// (reachability + after_statuses references) before the INSERT.
func (i *Instance) CreateTaskStatus(
	ctx context.Context,
	params CreateTaskStatusParams,
	tx ...pgx.Tx,
) (TaskStatus, error) {
	if err := validateStatusName(params.Name); err != nil {
		return TaskStatus{}, err
	}

	after := dedupeIDs(params.AfterStatuses)
	if !params.FromTodo && len(after) == 0 {
		return TaskStatus{}, ErrUnreachableStatus
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return TaskStatus{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	scope := statusScope{project: params.Project}
	if params.Group != nil {
		scope = statusScope{group: types.NewNullIDV7FromIDV7(params.Group)}
	} else if err = i.requireOwnStatuses(ctx, q, params.Project); err != nil {
		return TaskStatus{}, err
	}
	// `after_statuses` ids must all reference statuses in the same
	// project (or group) — PG can't FK array elements without triggers,
	// so the domain layer enforces it. (No self-reference check on
	// Create: the row's id doesn't exist yet.)
	if err = i.validateAfterStatusesScope(ctx, q, scope, types.IDV7{}, after); err != nil {
		return TaskStatus{}, err
	}

	dbParams := &repository.InsertTaskStatusParams{
		Project:       scope.projectArg(),
		ProjectGroup:  scope.group,
		Name:          params.Name,
		FromTodo:      params.FromTodo,
		AfterStatuses: after,
		VisualEditorX: db.FromFloat8PTR(params.VisualEditorX),
		VisualEditorY: db.FromFloat8PTR(params.VisualEditorY),
		Completes:     params.Completes,
	}
	if params.Color != "" {
		dbParams.Color = db.FromString(params.Color)
	}
	row, err := q.InsertTaskStatus(ctx, dbParams)
	if db.IsUniqueViolation(err) {
		return TaskStatus{}, ErrUsedStatusName
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to insert task status")
		return TaskStatus{}, db.Error(err)
	}
	if err = i.publishStatusEvent(ctx, tx[0], scope, EventStatusCreated, row.ID); err != nil {
		return TaskStatus{}, err
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return TaskStatus{}, err
	}
	return taskStatusFromDB(row), nil
}

// GetTaskStatus retrieves a task status by id. Cross-project access
// must be enforced by the caller (compare `Status.Project` against
// the request's project).
func (i *Instance) GetTaskStatus(ctx context.Context, id types.IDV7, tx ...pgx.Tx) (TaskStatus, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectTaskStatusByID(ctx, id)
	if db.IsErrNotFound(err) {
		return TaskStatus{}, ErrNoSuchTaskStatus
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get task status")
		return TaskStatus{}, db.Error(err)
	}
	return taskStatusFromDB(row), nil
}

// ListTaskStatuses returns the statuses of a project ordered by
// `id ASC` (creation order): its own, or its group's while it inherits
// them. Not paginated — typical projects have a handful of statuses.
func (i *Instance) ListTaskStatuses(
	ctx context.Context,
	project types.IDV7,
	tx ...pgx.Tx,
) ([]TaskStatus, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectTaskStatuses(ctx, project)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list task statuses")
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, taskStatusFromDB), nil
}

// ListGroupTaskStatuses returns the statuses of a project group, in
// creation order.
func (i *Instance) ListGroupTaskStatuses(ctx context.Context, group types.IDV7, tx ...pgx.Tx) ([]TaskStatus, error) {
	rows, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).SelectGroupTaskStatuses(ctx, group)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list project group task statuses")
		return nil, db.Error(err)
	}
	return slicesteroid.Map(rows, taskStatusFromDB), nil
}

// StatusInProject returns a task status of the project's set (its own,
// or its group's while it inherits them), or [ErrNoSuchTaskStatus].
func (i *Instance) StatusInProject(
	ctx context.Context,
	project, id types.IDV7,
	tx ...pgx.Tx,
) (TaskStatus, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		SelectTaskStatusOfProject(ctx, &repository.SelectTaskStatusOfProjectParams{Project: project, ID: id})
	if db.IsErrNotFound(err) {
		return TaskStatus{}, ErrNoSuchTaskStatus
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to get a task status of a project")
		return TaskStatus{}, db.Error(err)
	}
	return taskStatusFromDB(row), nil
}

// OwnTaskStatus returns a status the project's status routes may change:
// one of its own. A status of its group, which it inherits, is an
// [*InheritedError] ([ErrTaskStatusManagedByGroup]) naming the group;
// any other is [ErrNoSuchTaskStatus].
func (i *Instance) OwnTaskStatus(ctx context.Context, project, id types.IDV7, tx ...pgx.Tx) (TaskStatus, error) {
	s, err := i.StatusInProject(ctx, project, id, tx...)
	if err != nil {
		return TaskStatus{}, err
	}
	if s.Group.Valid {
		return TaskStatus{}, i.statusManagedByGroup(ctx, s.Group.IDV7)
	}
	return s, nil
}

// GroupTaskStatus returns a status of the project group, or
// [ErrNoSuchTaskStatus].
func (i *Instance) GroupTaskStatus(ctx context.Context, group, id types.IDV7, tx ...pgx.Tx) (TaskStatus, error) {
	s, err := i.GetTaskStatus(ctx, id, tx...)
	if err != nil {
		return TaskStatus{}, err
	}
	if !s.Group.Valid || s.Group.IDV7 != group {
		return TaskStatus{}, ErrNoSuchTaskStatus
	}
	return s, nil
}

// UpdateTaskStatus partially updates a task status. The merged state
// is re-validated for reachability, self-reference, and same-project
// after_statuses references. Turning `Completes` on completes no task
// already in the status: the returned status tells how many are open.
func (i *Instance) UpdateTaskStatus(
	ctx context.Context,
	id types.IDV7,
	params UpdateTaskStatusParams,
	tx ...pgx.Tx,
) (TaskStatus, error) {
	if params.Name != nil {
		if err := validateStatusName(*params.Name); err != nil {
			return TaskStatus{}, err
		}
	}

	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return TaskStatus{}, err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	// Load the current row so the post-merge reachability check sees
	// the actual final shape, not just the supplied delta.
	current, err := q.SelectTaskStatusByID(ctx, id)
	if db.IsErrNotFound(err) {
		return TaskStatus{}, ErrNoSuchTaskStatus
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to load task status before update")
		return TaskStatus{}, db.Error(err)
	}

	mergedFromTodo := current.FromTodo
	if params.FromTodo != nil {
		mergedFromTodo = *params.FromTodo
	}
	mergedAfter := current.AfterStatuses
	if params.AfterStatuses != nil {
		mergedAfter = dedupeIDs(*params.AfterStatuses)
	}
	if !mergedFromTodo && len(mergedAfter) == 0 {
		return TaskStatus{}, ErrUnreachableStatus
	}

	scope := scopeOf(current)
	if err = i.validateAfterStatusesScope(ctx, q, scope, id, mergedAfter); err != nil {
		return TaskStatus{}, err
	}

	row, err := q.UpdateTaskStatus(ctx, buildUpdateTaskStatusParams(id, params, mergedAfter))
	if db.IsUniqueViolation(err) {
		return TaskStatus{}, ErrUsedStatusName
	}
	if db.IsErrNotFound(err) {
		return TaskStatus{}, ErrNoSuchTaskStatus
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to update task status")
		return TaskStatus{}, db.Error(err)
	}
	if err = i.publishStatusEvent(ctx, tx[0], scope, EventStatusUpdated, row.ID); err != nil {
		return TaskStatus{}, err
	}
	s := taskStatusFromDB(row)
	if row.Completes && !current.Completes {
		if s.OpenTasks, err = i.countOpenTasks(ctx, q, id); err != nil {
			return TaskStatus{}, err
		}
	}

	if err = db.CommitIfOwned(ctx, &ownTx); err != nil {
		return TaskStatus{}, err
	}
	return s, nil
}

// DeleteTaskStatus deletes a task status, a project's or a group's.
// Refuses to delete when the status is still in use:
//
//   - any task carries it as its `status` (for a group's status, a task
//     of any project inheriting it) → [ErrTaskStatusInUse]
//   - any other status names it in `after_statuses` → [ErrTaskStatusReferenced]
//
// The `tasks_status_fk` is `ON DELETE RESTRICT` as a defense-in-depth
// — both checks should fire first with typed errors that the REST
// layer maps to 409.
func (i *Instance) DeleteTaskStatus(ctx context.Context, id types.IDV7, tx ...pgx.Tx) error {
	ownTx, tx, err := db.EnsureTx(ctx, i.db, tx)
	if err != nil {
		return err
	}
	defer db.RollbackIfNeeded(ctx, &ownTx, i.logger)

	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)

	// Load to discover the project (needed for the referencing-statuses
	// query) and to surface ErrNoSuchTaskStatus if the row is gone.
	current, err := q.SelectTaskStatusByID(ctx, id)
	if db.IsErrNotFound(err) {
		return ErrNoSuchTaskStatus
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to load task status before delete")
		return db.Error(err)
	}

	usedBy, err := q.CountTasksWithStatus(ctx, types.NewNullIDV7FromIDV7(&id))
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count tasks with status")
		return db.Error(err)
	}
	if usedBy > 0 {
		return fmt.Errorf("%w: %d task(s)", ErrTaskStatusInUse, usedBy)
	}

	scope := scopeOf(current)
	refBy, err := q.CountStatusesReferencing(ctx, &repository.CountStatusesReferencingParams{
		Project:      scope.projectArg(),
		ProjectGroup: scope.group,
		Status:       id,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count statuses referencing this status")
		return db.Error(err)
	}
	if refBy > 0 {
		return fmt.Errorf("%w: %d status(es)", ErrTaskStatusReferenced, refBy)
	}

	// Boards referencing the status drop it rather than block the delete.
	projects, err := i.scopeProjects(ctx, q, scope)
	if err != nil {
		return err
	}
	for _, project := range projects {
		if err = q.RemoveStatusFromProjectBoards(ctx, &repository.RemoveStatusFromProjectBoardsParams{
			Project: project,
			Status:  id,
		}); err != nil {
			i.logger.With(zap.Error(err)).Warn("failed to remove deleted status from boards")
			return db.Error(err)
		}
	}

	if err = q.DeleteTaskStatus(ctx, id); err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to delete task status")
		return db.Error(err)
	}
	if err = i.publishStatusEvent(ctx, tx[0], scope, EventStatusDeleted, id); err != nil {
		return err
	}

	return db.CommitIfOwned(ctx, &ownTx)
}

// CountTasksWithStatus returns how many tasks reference a given
// status. Used by the REST delete-status endpoint to surface a
// confirmation count to the caller (the actual delete-blocking
// happens inside [Instance.DeleteTaskStatus]).
func (i *Instance) CountTasksWithStatus(ctx context.Context, status types.IDV7, tx ...pgx.Tx) (int64, error) {
	n, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		CountTasksWithStatus(ctx, types.NewNullIDV7FromIDV7(&status))
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count tasks with status")
		return 0, db.Error(err)
	}
	return n, nil
}

// countOpenTasks counts the open tasks in a status.
func (i *Instance) countOpenTasks(ctx context.Context, q repository.TXQuerier, status types.IDV7) (*int64, error) {
	n, err := q.CountOpenTasksWithStatus(ctx, status)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count the open tasks with status")
		return nil, db.Error(err)
	}
	return &n, nil
}

// buildUpdateTaskStatusParams maps the partial-update domain params
// onto the sqlc args struct, keeping `UpdateTaskStatus` itself shy of
// gocognit's threshold.
func buildUpdateTaskStatusParams(
	id types.IDV7,
	params UpdateTaskStatusParams,
	mergedAfter []types.IDV7,
) *repository.UpdateTaskStatusParams {
	out := &repository.UpdateTaskStatusParams{ID: id}
	if params.Name != nil {
		out.Name = db.FromString(*params.Name)
	}
	if params.Color != nil {
		out.Color = db.FromString(*params.Color)
	}
	if params.FromTodo != nil {
		out.FromTodo = db.FromBool(*params.FromTodo)
	}
	if params.AfterStatuses != nil {
		out.AfterStatuses = mergedAfter
	}
	if params.VisualEditorX != nil {
		out.VisualEditorX = db.FromFloat8(*params.VisualEditorX)
	}
	if params.VisualEditorY != nil {
		out.VisualEditorY = db.FromFloat8(*params.VisualEditorY)
	}
	if params.Completes != nil {
		out.Completes = db.FromBool(*params.Completes)
	}
	return out
}

// validateAfterStatusesScope verifies that every id in `after`:
//
//   - is not equal to `selfID` (no self-references; pass a zero IDV7
//     to skip when there is no self yet — i.e. on Create)
//   - resolves to an existing `tasks_statuses` row of the scope (the
//     project's own statuses, or the group's)
//
// Walks the list with one bulk lookup; the typical project has < 10
// statuses so the seq scan inside the project filter is trivial.
func (i *Instance) validateAfterStatusesScope(
	ctx context.Context,
	q repository.TXQuerier,
	scope statusScope,
	selfID types.IDV7,
	after []types.IDV7,
) error {
	if len(after) == 0 {
		return nil
	}
	want := make(map[types.IDV7]struct{}, len(after))
	for _, id := range after {
		if !selfID.Zero() && id == selfID {
			return fmt.Errorf("%w: self-reference", ErrInvalidStatusReference)
		}
		want[id] = struct{}{}
	}

	rows, err := i.scopeStatuses(ctx, q, scope)
	if err != nil {
		return err
	}
	for _, r := range rows {
		delete(want, r.ID)
	}
	if len(want) == 0 {
		return nil
	}
	// At least one id didn't match a status in this project.
	return fmt.Errorf("%w: one or more ids do not belong to the project", ErrInvalidStatusReference)
}

func validateStatusName(name string) error {
	if name == "" || len(name) > MaxStatusNameLength {
		return ErrInvalidStatusName
	}
	return nil
}

// dedupeIDs removes duplicates while preserving first-occurrence order.
// nil input returns nil so callers can distinguish "no value provided"
// from "explicit empty list" upstream.
func dedupeIDs(ids []types.IDV7) []types.IDV7 {
	if ids == nil {
		return nil
	}
	seen := make(map[types.IDV7]struct{}, len(ids))
	out := make([]types.IDV7, 0, len(ids))
	for _, id := range ids {
		if _, ok := seen[id]; ok {
			continue
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	return out
}

// statusScope is whose statuses: a project's (`project`) or a group's
// (`group` valid).
type statusScope struct {
	project types.IDV7
	group   types.NullIDV7
}

// scopeOf is the scope of a status row.
func scopeOf(r *repository.TasksStatus) statusScope {
	if r.ProjectGroup.Valid {
		return statusScope{group: r.ProjectGroup}
	}
	return statusScope{project: r.Project.IDV7}
}

// projectArg is the project of the scope as a nullable query argument.
func (s statusScope) projectArg() types.NullIDV7 {
	if s.group.Valid {
		return types.NullIDV7{}
	}
	return types.NewNullIDV7FromIDV7(&s.project)
}

// scopeStatuses lists the statuses of the scope.
func (i *Instance) scopeStatuses(
	ctx context.Context,
	q repository.TXQuerier,
	scope statusScope,
) ([]*repository.TasksStatus, error) {
	var (
		rows []*repository.TasksStatus
		err  error
	)
	if scope.group.Valid {
		rows, err = q.SelectGroupTaskStatuses(ctx, scope.group.IDV7)
	} else {
		rows, err = q.SelectTaskStatuses(ctx, scope.project)
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list task statuses")
		return nil, db.Error(err)
	}
	return rows, nil
}

// scopeProjects are the projects using the statuses of the scope: the
// project, or the group's projects inheriting them.
func (i *Instance) scopeProjects(ctx context.Context, q repository.TXQuerier, scope statusScope) ([]types.IDV7, error) {
	if !scope.group.Valid {
		return []types.IDV7{scope.project}, nil
	}
	ids, err := q.SelectGroupInheritingProjects(ctx, scope.group.IDV7)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list the projects inheriting a group's statuses")
		return nil, db.Error(err)
	}
	return ids, nil
}

// publishStatusEvent publishes a change of a status of the scope: to the
// project, or to the group (`statuses.changed`) and as `eventType` to
// each project inheriting its statuses.
func (i *Instance) publishStatusEvent(
	ctx context.Context,
	tx pgx.Tx,
	scope statusScope,
	eventType string,
	id types.IDV7,
) error {
	projects, err := i.scopeProjects(ctx, repository.QWithOptionalTX(i.db.Write().GetRepository(), tx), scope)
	if err != nil {
		return err
	}
	for _, project := range projects {
		if err = i.publishEvent(ctx, tx, project, eventType, eventData{ID: new(id)}); err != nil {
			return err
		}
	}
	if !scope.group.Valid {
		return nil
	}
	return i.publishGroupEvent(ctx, tx, scope.group.IDV7, EventStatusesChanged, eventData{ID: new(id)})
}

// requireOwnStatuses refuses a change of the statuses of a project that
// inherits its group's: an [*InheritedError] naming the group.
func (i *Instance) requireOwnStatuses(ctx context.Context, q repository.TXQuerier, project types.IDV7) error {
	row, err := q.SelectProjectStatusesScope(ctx, project)
	if db.IsErrNotFound(err) {
		return ErrNoSuchProject
	}
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read where a project's statuses come from")
		return db.Error(err)
	}
	if !row.StatusesFromGroup {
		return nil
	}
	return i.statusManagedByGroup(ctx, row.ProjectGroup.IDV7)
}

// statusManagedByGroup is [ErrTaskStatusManagedByGroup] naming `group`.
func (i *Instance) statusManagedByGroup(ctx context.Context, group types.IDV7) error {
	refs, err := i.GroupRefs(ctx, []types.IDV7{group}, Actor{Workspace: Admin(true)})
	if err != nil {
		return err
	}
	ref, found := refs[group]
	if !found {
		ref = GroupRef{ID: group}
	}
	return &InheritedError{Err: ErrTaskStatusManagedByGroup, Group: ref}
}

func taskStatusFromDB(r *repository.TasksStatus) TaskStatus {
	return TaskStatus{
		ID:            r.ID,
		Project:       r.Project.IDV7,
		Group:         r.ProjectGroup,
		Name:          r.Name,
		Color:         db.ToString(r.Color),
		FromTodo:      r.FromTodo,
		AfterStatuses: r.AfterStatuses,
		VisualEditorX: db.ToFloat8PTR(r.VisualEditorX),
		VisualEditorY: db.ToFloat8PTR(r.VisualEditorY),
		Completes:     r.Completes,
		CreatedAt:     r.CreatedAt,
		UpdatedAt:     r.UpdatedAt,
	}
}
