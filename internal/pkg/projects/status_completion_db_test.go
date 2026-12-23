package projects_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/adminlogs"
	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// Test_Instance_CompletingStatus_SQL covers what statuses completing their
// tasks do, in each way a task gets a status, for a project's own
// statuses and its group's.
func Test_Instance_CompletingStatus_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t, "20261223163048_add_completes_to_tasks_statuses.sql")
	s := newTasksSeed(t, tx)
	me := s.user()
	i, m := getInstance(t)
	m.broker.On("Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(types.NewIDV7Random(), nil).Maybe()
	m.live.On("PublishGroup", mock.Anything, mock.Anything, mock.Anything).Return(nil).Maybe()
	// No cache: each project is read from the database.
	m.store.On("Once", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).
		Return(func(ctx context.Context, _ string, dest any, _ time.Duration, fn cachestore.OnceFn, _ ...bool) error {
			row, err := fn(ctx)
			if err != nil {
				return err
			}
			*dest.(**repository.SelectProjectByIDRow) = row.(*repository.SelectProjectByIDRow)
			return nil
		}).Maybe()
	m.store.On("Delete", mock.Anything, mock.Anything).Return().Maybe()
	m.adminLogs.On("Create", mock.Anything, mock.Anything, mock.Anything).Return(&adminlogs.AdminLog{}, nil).Maybe()

	own := s.project("Own", 0, false, me)
	group := types.NewIDV7Random()
	s.exec(`INSERT INTO projects_groups (id, workspace, name, slug) VALUES ($1, $2, 'Group', 'group')`, group, s.ws)
	inheriting := s.project("Inheriting", 0, false, me)
	s.exec(`UPDATE projects SET project_group = $1, statuses_from_group = TRUE WHERE id = $2`, group, inheriting)

	set := func(id types.IDV7) types.Patch[types.IDV7] { return types.Patch[types.IDV7]{Set: true, Value: &id} }

	for name, tc := range map[string]struct {
		project types.IDV7
		group   *types.IDV7
	}{
		"a project's own status": {project: own},
		"its group's status":     {project: inheriting, group: &group},
	} {
		t.Run(name, func(t *testing.T) {
			doing, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
				Project: tc.project, Group: tc.group, Name: "Doing", FromTodo: true,
			}, tx)
			require.NoError(t, err)
			assert.False(t, doing.Completes, "off by default")
			done, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
				Project: tc.project, Group: tc.group, Name: "Done", FromTodo: true, Completes: true,
			}, tx)
			require.NoError(t, err)
			assert.True(t, done.Completes)

			task, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
				Project: tc.project, Name: "Born done", Status: &done.ID, Actor: &me,
			}, tx)
			require.NoError(t, err)
			assert.NotNil(t, task.CompletedAt, "created in it")

			task, err = i.UpdateTask(
				t.Context(),
				task.ID,
				projects.UpdateTaskParams{Status: set(doing.ID), Actor: &me},
				tx,
			)
			require.NoError(t, err)
			assert.Nil(t, task.CompletedAt, "reopened when it leaves")

			task, err = i.UpdateTask(
				t.Context(),
				task.ID,
				projects.UpdateTaskParams{Status: set(done.ID), Actor: &me},
				tx,
			)
			require.NoError(t, err)
			assert.NotNil(t, task.CompletedAt, "updated to it")

			task, err = i.MoveTask(t.Context(), projects.MoveTaskParams{
				Task: task.ID, Status: types.Patch[types.IDV7]{Set: true}, Actor: &me,
			}, tx)
			require.NoError(t, err)
			assert.Nil(t, task.CompletedAt, "todo does not complete")

			sub, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
				Project: tc.project, ParentTask: &task.ID, Name: "Sub", Actor: &me,
			}, tx)
			require.NoError(t, err)
			task, err = i.MoveTask(
				t.Context(),
				projects.MoveTaskParams{Task: task.ID, Status: set(done.ID), Actor: &me},
				tx,
			)
			require.NoError(t, err)
			assert.NotNil(t, task.CompletedAt, "moved to it")
			sub, err = i.GetTask(t.Context(), sub.ID, tx)
			require.NoError(t, err)
			assert.Nil(t, sub.CompletedAt, "its sub-tasks are left alone")

			sub, err = i.UpdateTask(
				t.Context(),
				sub.ID,
				projects.UpdateTaskParams{Status: set(done.ID), Actor: &me},
				tx,
			)
			require.NoError(t, err)
			assert.NotNil(t, sub.CompletedAt, "a sub-task too")

			_, err = i.SetTaskClosed(t.Context(), task.ID, true, &me, tx)
			require.NoError(t, err)
			task, err = i.UpdateTask(
				t.Context(),
				task.ID,
				projects.UpdateTaskParams{Status: set(doing.ID), Actor: &me},
				tx,
			)
			require.NoError(t, err)
			assert.True(t, task.Closed, "a closed task stays closed")
			task, err = i.UpdateTask(
				t.Context(),
				task.ID,
				projects.UpdateTaskParams{Status: set(done.ID), Actor: &me},
				tx,
			)
			require.NoError(t, err)
			assert.True(t, task.Closed)

			// Turned on for a status with tasks: they stay as they are.
			for _, state := range []string{"NULL, NULL", "NOW(), NULL", "NULL, NOW()"} {
				s.number++
				s.exec(
					`INSERT INTO tasks (project, workspace, number, name, status, position, completed_at, archived_at)
					VALUES ($1, $2, $3, 'T', $4, 0, `+state+`)`,
					tc.project,
					s.ws,
					1000+s.number,
					doing.ID,
				)
			}
			doing, err = i.UpdateTaskStatus(
				t.Context(),
				doing.ID,
				projects.UpdateTaskStatusParams{Completes: new(true)},
				tx,
			)
			require.NoError(t, err)
			assert.Equal(t, new(int64(1)), doing.OpenTasks, "neither the completed nor the archived one")
		})
	}

	t.Run("a copy of the group's statuses keeps the flag, and its tasks their completion", func(t *testing.T) {
		completed := func() int {
			var n int
			require.NoError(t, tx.QueryRow(t.Context(),
				`SELECT COUNT(1) FROM tasks WHERE project = $1 AND completed_at IS NOT NULL`, inheriting).Scan(&n))
			return n
		}
		before := completed()
		require.NotZero(t, before)
		_, err := i.SwitchStatusesInheritance(t.Context(), inheriting, projects.SwitchStatusesParams{
			Actor: projects.Actor{User: me, Workspace: projects.Admin(true)},
		}, tx)
		require.NoError(t, err)
		statuses, err := i.ListTaskStatuses(t.Context(), inheriting, tx)
		require.NoError(t, err)
		require.Len(t, statuses, 2)
		for _, st := range statuses {
			assert.Equal(t, inheriting, st.Project)
			assert.True(t, st.Completes, st.Name)
		}
		assert.Equal(t, before, completed())
	})
}
