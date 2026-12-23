package projects

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/viaapp"
	"busypeople.tech/server/pkg/types"
)

// completionEffect is what a change of status, or a move, does to a
// task's completion.
type completionEffect int

const (
	// completionKept leaves the task open, completed or closed.
	completionKept completionEffect = iota
	// completionSet completes the task.
	completionSet
	// completionCleared reopens a completed task.
	completionCleared
	// closingCleared reopens a closed task.
	closingCleared
)

// statusChangeEffect is what giving `t` the status `to` does to its
// completion, `completes` telling that status completes tasks: an open
// task reaching one is completed; a completed task leaving one for a
// status that does not complete (todo included) is reopened, however it
// was completed. A closed task stays closed, and a task keeping its
// status is left alone.
func (i *Instance) statusChangeEffect(
	ctx context.Context,
	q repository.TXQuerier,
	t Task,
	to types.NullIDV7,
	completes bool,
) (completionEffect, error) {
	switch {
	case t.Closed || sameNullID(t.Status, to):
		return completionKept, nil
	case t.CompletedAt == nil && completes:
		return completionSet, nil
	case t.CompletedAt == nil || completes:
		return completionKept, nil
	}
	left, err := i.statusCompletes(ctx, q, t.Status)
	if err != nil || !left {
		return completionKept, err
	}
	return completionCleared, nil
}

// moveEffect is what a move of `t` to `pl` does to its completion:
// [Instance.statusChangeEffect], unless the move reopens a done task.
// Moved to a status that completes, even its own, that task ends up
// completed instead.
func (i *Instance) moveEffect(
	ctx context.Context,
	q repository.TXQuerier,
	t Task,
	pl placement,
	params MoveTaskParams,
) (completionEffect, error) {
	if !params.Reopen || t.CompletedAt == nil {
		return i.statusChangeEffect(ctx, q, t, pl.status, pl.completes)
	}
	completes := pl.completes
	if params.Status.Set && sameNullID(t.Status, pl.status) {
		var err error
		if completes, err = i.statusCompletes(ctx, q, pl.status); err != nil {
			return completionKept, err
		}
	}
	switch {
	case completes && t.Closed:
		return completionSet, nil
	case completes:
		return completionKept, nil
	case t.Closed:
		return closingCleared, nil
	}
	return completionCleared, nil
}

// statusCompletes tells whether a status completes tasks; todo does not.
func (i *Instance) statusCompletes(
	ctx context.Context,
	q repository.TXQuerier,
	status types.NullIDV7,
) (bool, error) {
	if !status.Valid {
		return false, nil
	}
	row, err := q.SelectTaskStatusByID(ctx, status.IDV7)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to read whether a status completes tasks")
		return false, db.Error(err)
	}
	return row.Completes, nil
}

// applyCompletion completes or reopens `t`, whose status or place just
// changed, and emits what [Instance.SetTaskCompleted] (or
// [Instance.SetTaskClosed], for a closed task) emits: `TaskCompleted`, the
// live events, the parent's included, and the activity. The returned task
// keeps the labels and the activity of `t`: that of its status change.
// Its sub-tasks are left alone.
func (i *Instance) applyCompletion(
	ctx context.Context,
	q repository.TXQuerier,
	tx pgx.Tx,
	t Task,
	effect completionEffect,
	actor *types.IDV7,
) (Task, error) {
	if effect == completionKept {
		return t, nil
	}
	on, flag := effect == completionSet, taskFlagCompleted
	if effect == closingCleared {
		flag = taskFlagClosed
	}
	app, appName := viaapp.Columns(ctx)
	row, err := q.SetTaskCompleted(ctx, &repository.SetTaskCompletedParams{
		ID: t.ID, Column2: on, ViaApp: app, ViaAppName: appName,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to set the completion of a task changing status")
		return Task{}, db.Error(err)
	}
	out := taskFromDB(row)
	out.Labels, out.Activity = t.Labels, t.Activity
	if _, err = i.announceTaskFlag(ctx, tx, out, on, flag, actor, true); err != nil {
		return Task{}, err
	}
	return out, nil
}

// completionApplied runs once the transaction of an applied effect is
// committed: the open-task count of the cached project changed.
func (i *Instance) completionApplied(ctx context.Context, effect completionEffect, project types.IDV7) {
	if effect == completionKept {
		return
	}
	countCompletion(effect)
	i.cache.Delete(ctx, getProjectIDCacheKey(project))
}

// countCompletion counts a task an effect completed.
func countCompletion(effect completionEffect) {
	if effect == completionSet {
		TasksCompletedTotal.Inc()
	}
}
