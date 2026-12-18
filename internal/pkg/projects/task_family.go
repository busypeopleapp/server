package projects

import (
	"context"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
)

// TaskParent is the parent of a sub-task, as answers about one task, and
// the member's task list, name it: its number and name, and the counts of
// its sub-tasks (archived ones left out), for its progress.
type TaskParent struct {
	ID                types.IDV7
	Number            int64
	Name              string
	SubTasksCount     int64
	SubTasksDoneCount int64
}

// TaskFamily returns `t` with the counts of its sub-tasks and comments,
// and its parent for a sub-task (nil for a top-level task). It reads them
// now, from the primary, so that after a change (a sub-task completed,
// archived, created) they include it: the task a mutation returns has no
// counts.
func (i *Instance) TaskFamily(ctx context.Context, t Task, tx ...pgx.Tx) (Task, *TaskParent, error) {
	q := repository.QWithOptionalTX(i.db.Write().GetRepository(), tx...)
	comments, err := q.CountTaskComments(ctx, t.ID)
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count the comments of a task")
		return Task{}, nil, db.Error(err)
	}
	t.CommentsCount = comments
	if t.ParentTask.Valid {
		row, errParent := q.SelectTaskByID(ctx, t.ParentTask.IDV7)
		if db.IsErrNotFound(errParent) {
			return t, nil, nil
		}
		if errParent != nil {
			i.logger.With(zap.Error(errParent)).Warn("failed to read the parent of a sub-task")
			return Task{}, nil, db.Error(errParent)
		}
		t.SubTasksCount, t.SubTasksDoneCount = 0, 0
		return t, &TaskParent{
			ID: row.Task.ID, Number: row.Task.Number, Name: row.Task.Name,
			SubTasksCount: row.SubTasksCount, SubTasksDoneCount: row.SubTasksDoneCount,
		}, nil
	}
	counts, err := q.CountSubTasks(ctx, types.NewNullIDV7FromIDV7(&t.ID))
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count the sub-tasks of a task")
		return Task{}, nil, db.Error(err)
	}
	t.SubTasksCount, t.SubTasksDoneCount = counts.SubTasksCount, counts.SubTasksDoneCount
	return t, nil, nil
}

// taskEventData identifies a task in a live event: its id, and its parent
// for a sub-task.
func taskEventData(t Task) eventData {
	data := eventData{ID: new(t.ID)}
	if t.ParentTask.Valid {
		data.ParentTask = new(t.ParentTask.IDV7)
	}
	return data
}

// publishParentUpdated tells clients the parent of sub-task `t` changed:
// its sub-task counts did (a sub-task created, completed, archived or
// deleted). Nothing for a top-level task. Live only: the parent's row is
// unchanged, so its references and other broker consumers have nothing
// to learn.
func (i *Instance) publishParentUpdated(ctx context.Context, tx pgx.Tx, t Task) error {
	if !t.ParentTask.Valid {
		return nil
	}
	return i.publishEvent(ctx, tx, t.Project, EventTaskUpdated, eventData{ID: new(t.ParentTask.IDV7)})
}

// publishParentsUpdated is [Instance.publishParentUpdated] for a set of
// tasks: once per parent.
func (i *Instance) publishParentsUpdated(ctx context.Context, tx pgx.Tx, tasks []Task) error {
	seen := map[types.IDV7]bool{}
	for _, t := range tasks {
		if !t.ParentTask.Valid || seen[t.ParentTask.IDV7] {
			continue
		}
		seen[t.ParentTask.IDV7] = true
		if err := i.publishParentUpdated(ctx, tx, t); err != nil {
			return err
		}
	}
	return nil
}

// publishCascadedDeletes announces the sub-tasks the delete of their
// parent cascades to, `ids` read before it: one TaskDeleted each, so the
// pages whose to-dos link them learn they are gone, and a live event.
// Their activity stays the parent's.
func (i *Instance) publishCascadedDeletes(ctx context.Context, tx pgx.Tx, parent Task, ids []types.IDV7) error {
	for _, id := range ids {
		sub := Task{ID: id, Project: parent.Project, ParentTask: types.NewNullIDV7FromIDV7(&parent.ID)}
		if err := i.publishTaskDeleted(ctx, tx, sub); err != nil {
			return err
		}
	}
	return nil
}
