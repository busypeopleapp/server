package projects

import (
	"context"
	"errors"
	"math"
	"slices"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// ErrNestedWithParent is returned by [Instance.ListTasksNested] when the
// listing is restricted to the sub-tasks of a parent.
var ErrNestedWithParent = errors.New("a nested listing cannot be restricted to a parent")

// NestedTask is a top-level task of [Instance.ListTasksNested], with its
// sub-tasks matching the filters.
type NestedTask struct {
	Task

	// Matches is false when the task is listed only because some of its
	// sub-tasks match the filters.
	Matches bool
	// SubTasks are the task's sub-tasks matching the filters, in their
	// manual order.
	SubTasks []Task
}

// ListTasksNested lists top-level tasks like [Instance.ListTasks], each
// with its sub-tasks matching the filters, completed ones included with
// [ListTasksParams.SubTasksCompleted]. A top-level task is listed
// when it matches the filters, or when one of its sub-tasks does and the
// task itself passes [ListTasksParams.Archived]. Sub-tasks match
// [ListTasksParams.Milestone], [ListTasksParams.Sprint],
// [ListTasksParams.WithMilestone] and [ListTasksParams.WithSprint] by
// their parent's; the other filters by their own values.
// [ListTasksParams.TopLevelOnly] is implied and
// [ListTasksParams.ParentTask] is refused ([ErrNestedWithParent]). The
// total counts the top-level tasks.
func (i *Instance) ListTasksNested(
	ctx context.Context,
	params ListTasksParams,
	tx ...pgx.Tx,
) ([]NestedTask, int64, error) {
	if params.ParentTask != nil {
		return nil, 0, ErrNestedWithParent
	}
	dbParams, err := selectTasksParams(params)
	if err != nil {
		return nil, 0, err
	}
	dbParams.Nested = db.FromBool(true)
	dbParams.InheritPlanning = db.FromBool(true)
	dbParams.TopLevelOnly = db.FromBoolPTR(nil)

	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	rows, err := q.SelectTasks(ctx, dbParams)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list nested tasks")
		return nil, 0, db.Error(err)
	}
	if len(rows) == 0 {
		return nil, 0, nil
	}

	parents := make([]types.IDV7, len(rows))
	tasks := make([]Task, len(rows))
	for idx, r := range rows {
		parents[idx] = r.Task.ID
		tasks[idx] = taskWithCounts(&r.Task, r.SubTasksCount, r.SubTasksDoneCount, r.CommentsCount)
	}
	subTasks, err := i.nestedSubTasks(ctx, q, dbParams, parents, params.SubTasksCompleted)
	if err != nil {
		return nil, 0, err
	}
	all := slices.Concat(tasks, subTasks)
	if err = i.loadTasksLabels(ctx, all, tx...); err != nil {
		return nil, 0, err
	}

	byParent := make(map[types.IDV7][]Task, len(rows))
	for _, st := range all[len(tasks):] {
		byParent[st.ParentTask.IDV7] = append(byParent[st.ParentTask.IDV7], st)
	}
	out := make([]NestedTask, len(rows))
	for idx, r := range rows {
		out[idx] = NestedTask{Task: all[idx], Matches: r.Matches, SubTasks: byParent[r.Task.ID]}
	}
	return out, rows[0].FullCount, nil
}

// nestedSubTasks reads the sub-tasks of parents matching the filters of a
// nested listing, in their manual order; completed ones too when
// completed is set, whatever the listing's own completed filter.
func (i *Instance) nestedSubTasks(
	ctx context.Context,
	q repository.TXQuerier,
	listParams *repository.SelectTasksParams,
	parents []types.IDV7,
	completed bool,
) ([]Task, error) {
	params := *listParams
	if completed {
		params.Completed = db.FromBool(true)
	}
	params.Nested = db.FromBoolPTR(nil)
	// Filters the top-level rows only: sub-tasks have none.
	params.WithSubTasks = db.FromBoolPTR(nil)
	params.Parents = parents
	params.Order = db.FromString(string(OrderTasksPosition))
	params.Desc = db.FromBoolPTR(nil)
	params.Limit = math.MaxInt32
	params.Offset = 0
	rows, err := q.SelectTasks(ctx, &params)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list nested sub-tasks")
		return nil, db.Error(err)
	}
	tasks := make([]Task, len(rows))
	for idx, r := range rows {
		tasks[idx] = taskWithCounts(&r.Task, r.SubTasksCount, r.SubTasksDoneCount, r.CommentsCount)
	}
	return tasks, nil
}
