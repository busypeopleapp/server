package projects

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/slicesteroid"
	"busypeople.tech/server/pkg/types"
)

// MyTasksParams are what [Instance.MyTasks] lists.
type MyTasksParams struct {
	Workspace types.IDV7
	User      types.IDV7
	// DueBefore keeps the tasks due before it, when set.
	DueBefore *time.Time
	// CurrentSprint keeps the tasks of their project's current sprint.
	CurrentSprint bool
	Limit         int32
	Offset        int32
}

// ProjectRef is a project as a task listed across projects names it.
type ProjectRef struct {
	ID                types.IDV7
	Name              string
	Slug              string
	MilestonesEnabled bool
	SprintsEnabled    bool
}

// MyTask is a task listed across projects, with its project, and its
// parent for a sub-task (nil for a top-level task).
type MyTask struct {
	Task

	Project ProjectRef
	Parent  *TaskParent
}

// DueTasks counts a member's open tasks by due day.
type DueTasks struct {
	// Overdue are due on a day before today; DueToday today.
	Overdue  int64
	DueToday int64
}

// MyTasks lists a member's open tasks across the projects of a workspace
// they are a member of: assigned to them, neither completed nor archived,
// archived projects left out. By due date (overdue first, oldest first,
// then due today, then later), then those without one, of their project's
// current sprint first, by position. With their total and their parents,
// in one query, and their labels in one more.
func (i *Instance) MyTasks(ctx context.Context, params MyTasksParams, tx ...pgx.Tx) ([]MyTask, int64, error) {
	q := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...)
	rows, err := q.SelectMyTasks(ctx, &repository.SelectMyTasksParams{
		Workspace: params.Workspace, Member: params.User, DueBefore: db.FromTimePTR(params.DueBefore),
		CurrentSprint: params.CurrentSprint, Limit: params.Limit, Offset: params.Offset,
	})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to list a member's tasks")
		return nil, 0, db.Error(err)
	}
	var total int64
	if len(rows) > 0 {
		total = rows[0].FullCount
	}
	tasks := slicesteroid.Map(rows, func(r *repository.SelectMyTasksRow) Task {
		return taskWithCounts(&r.Task, r.SubTasksCount, r.SubTasksDoneCount, r.CommentsCount)
	})
	if err = i.loadTasksLabels(ctx, tasks, tx...); err != nil {
		return nil, 0, err
	}
	out := make([]MyTask, len(rows))
	for k, r := range rows {
		out[k] = MyTask{Task: tasks[k], Project: ProjectRef{
			ID: r.Task.Project, Name: r.ProjectName, Slug: r.ProjectSlug,
			MilestonesEnabled: r.ProjectMilestonesEnabled, SprintsEnabled: r.ProjectSprintsEnabled,
		}}
		if r.Task.ParentTask.Valid && r.ParentNumber.Valid {
			out[k].Parent = &TaskParent{
				ID: r.Task.ParentTask.IDV7, Number: r.ParentNumber.Int64, Name: r.ParentName.String,
				SubTasksCount: r.ParentSubTasksCount, SubTasksDoneCount: r.ParentSubTasksDoneCount,
			}
		}
	}
	return out, total, nil
}

// MyDueTasks counts a member's open tasks, as [Instance.MyTasks] lists
// them, due on a day before `today` (the start of their day) and due
// today (before `tomorrow`).
func (i *Instance) MyDueTasks(
	ctx context.Context,
	workspace, user types.IDV7,
	today, tomorrow time.Time,
	tx ...pgx.Tx,
) (DueTasks, error) {
	row, err := repository.QWithOptionalTX(i.db.Read().GetRepository(), tx...).
		CountMyDueTasks(ctx, &repository.CountMyDueTasksParams{
			Workspace: workspace, Member: user, Today: today, Tomorrow: tomorrow,
		})
	if err != nil {
		i.logger.With(zap.Error(err)).Warn("failed to count a member's due tasks")
		return DueTasks{}, db.Error(err)
	}
	return DueTasks{Overdue: row.Overdue, DueToday: row.DueToday}, nil
}

// ProjectsLabelCategories are the label categories of several projects,
// by project, in two queries.
func (i *Instance) ProjectsLabelCategories(
	ctx context.Context,
	projects []types.IDV7,
	tx ...pgx.Tx,
) (map[types.IDV7][]labels.Category, error) {
	return i.labels.ProjectsCategories(ctx, projects, tx...)
}
