package projects_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/broker"
	"busypeople.tech/server/internal/pkg/broker/messages"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projectevents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

func Test_Instance_DeleteTask_SubTasks(t *testing.T) {
	pid := types.NewIDV7Random()
	actor := types.NewIDV7Random()

	t.Run("each sub-task the delete cascades to is announced", func(t *testing.T) {
		tid, sub := types.NewIDV7Random(), types.NewIDV7Random()
		i, m := getInstance(t)
		events := captureLive(m)

		m.write.ExpectBegin()
		expectLockTask(m, taskFixture{id: tid, project: pid})
		expectSubTaskIDs(m, tid, sub)
		m.write.ExpectExec("-- name: DeleteTask").WithArgs(tid).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectShift(m, pid, -1, 1, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{})
		expectBrokerTaskDeleted(m, tid, pid)
		expectBrokerTaskDeleted(m, sub, pid)
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask, repository.ProjectActivityActionDelete)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		require.NoError(t, i.DeleteTask(t.Context(), tid, &actor))
		assert.Equal(t, []string{
			`task.deleted {"id":"` + tid.String() + `"}`,
			`task.deleted {"id":"` + sub.String() + `","parent_task":"` + tid.String() + `"}`,
		}, *events)
	})

	t.Run("deleting a sub-task updates its parent", func(t *testing.T) {
		tid, parent := types.NewIDV7Random(), types.NewIDV7Random()
		i, m := getInstance(t)
		events := captureLive(m)

		m.write.ExpectBegin()
		expectLockTask(m, taskFixture{id: tid, project: pid, parent: types.NewNullIDV7FromIDV7(&parent)})
		m.write.ExpectExec("-- name: DeleteTask").WithArgs(tid).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		expectShift(m, pid, -1, 1, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&parent), types.NullIDV7{})
		expectBrokerTaskDeleted(m, tid, pid)
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectSubTask, repository.ProjectActivityActionDelete)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		require.NoError(t, i.DeleteTask(t.Context(), tid, &actor))
		assert.Equal(t, []string{
			`task.deleted {"id":"` + tid.String() + `","parent_task":"` + parent.String() + `"}`,
			`task.updated {"id":"` + parent.String() + `"}`,
		}, *events)
	})
}

func Test_Instance_SetTaskCompleted_SubTask(t *testing.T) {
	pid, tid, parent := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	actor := types.NewIDV7Random()
	now := time.Now().UTC()
	i, m := getInstance(t)
	events := captureLive(m)

	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(tid).
		WillReturnRows(m.write.NewRows([]string{"completed", "closed", "archived"}).AddRow(false, false, false))
	m.write.ExpectQuery("-- name: SetTaskCompleted").
		WithArgs(tid, true, types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(m.write.NewRows(taskRowColumns).
			AddRow(tid, pid, types.NewNullIDV7FromIDV7(&parent), "T",
				types.NullIDV7{}, types.NullIDV7{},
				pgtype.Timestamptz{}, pgtype.Timestamptz{Valid: true, Time: now}, pgtype.Timestamptz{},
				types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace,
				int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
		)
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.AnythingOfType("*messages.TaskCompleted"), mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
	expectActivityTask(t, m, tid, pid, actor,
		repository.ProjectActivitySubjectSubTask, repository.ProjectActivityActionComplete)
	m.write.ExpectCommit()
	expectInvalidateProjectCache(t, m, pid)

	_, err := i.SetTaskCompleted(t.Context(), tid, true, &actor)
	require.NoError(t, err)
	assert.Equal(t, []string{
		`task.updated {"id":"` + tid.String() + `","parent_task":"` + parent.String() + `"}`,
		`task.updated {"id":"` + parent.String() + `"}`,
	}, *events)
}

func Test_Instance_CompleteTaskWithSubTasks(t *testing.T) {
	pid, parent, sub, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()
	i, m := getInstance(t)
	events := captureLive(m)
	completedRow := func(id types.IDV7, of types.NullIDV7) *pgxmock.Rows {
		return m.write.NewRows(taskRowColumns).AddRow(id, pid, of, "T",
			types.NullIDV7{}, types.NullIDV7{},
			pgtype.Timestamptz{}, pgtype.Timestamptz{Valid: true, Time: now}, pgtype.Timestamptz{},
			types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace,
			int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false)
	}

	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(parent).
		WillReturnRows(m.write.NewRows([]string{"completed", "closed", "archived"}).AddRow(false, false, false))
	expectIDs(m, "SelectOpenSubTaskIDs", parent, sub)
	m.write.ExpectQuery("-- name: SetTaskCompleted").WithArgs(parent, true, types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(completedRow(parent, types.NullIDV7{}))
	expectActivityTask(t, m, parent, pid, actor,
		repository.ProjectActivitySubjectTask, repository.ProjectActivityActionComplete)
	// The sub-task, in the same transaction, with its own activity.
	m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(sub).
		WillReturnRows(m.write.NewRows([]string{"completed", "closed", "archived"}).AddRow(false, false, false))
	m.write.ExpectQuery("-- name: SetTaskCompleted").WithArgs(sub, true, types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(completedRow(sub, types.NewNullIDV7FromIDV7(&parent)))
	expectActivityTask(t, m, sub, pid, actor,
		repository.ProjectActivitySubjectSubTask, repository.ProjectActivityActionComplete)
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.AnythingOfType("*messages.TaskCompleted"), mock.Anything,
	).Return(types.NewIDV7Random(), nil).Twice()
	m.store.On("Delete", mock.Anything, mock.Anything).Return().Twice()
	m.write.ExpectCommit()

	_, err := i.CompleteTaskWithSubTasks(t.Context(), parent, &actor)
	require.NoError(t, err)
	assert.Equal(t, []string{
		`task.updated {"id":"` + parent.String() + `"}`,
		`task.updated {"id":"` + sub.String() + `","parent_task":"` + parent.String() + `"}`,
	}, *events, "the parent once: its own event covers its sub-tasks")
}

func Test_Instance_BulkUpdateTasks_Parents(t *testing.T) {
	pid, parent, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	t1, t2 := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()
	i, m := getInstance(t)
	events := captureLive(m)

	rows := m.write.NewRows(taskRowColumns)
	for _, id := range []types.IDV7{t1, t2} {
		rows.AddRow(id, pid, types.NewNullIDV7FromIDV7(&parent), "T",
			types.NullIDV7{}, types.NullIDV7{},
			pgtype.Timestamptz{}, pgtype.Timestamptz{Valid: true, Time: now}, pgtype.Timestamptz{},
			types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace,
			int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false)
	}
	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: UpdateTasksBatch").
		WithArgs(pid, false, types.NullIDV7{}, false, pgtype.Timestamptz{}, false, types.NullIDV7{}, false,
			pgtype.Int4{}, pgtype.Bool{Bool: true, Valid: true}, pgtype.Bool{}, types.NullIDV7{}, pgtype.Text{},
			[]types.IDV7{t1, t2}).
		WillReturnRows(rows)
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.AnythingOfType("*messages.TaskUpdated"), mock.Anything,
	).Return(types.NewIDV7Random(), nil).Twice()
	expectActivityTask(t, m, t1, pid, actor,
		repository.ProjectActivitySubjectSubTask, repository.ProjectActivityActionUpdate)
	expectActivityTask(t, m, t2, pid, actor,
		repository.ProjectActivitySubjectSubTask, repository.ProjectActivityActionUpdate)
	m.write.ExpectCommit()
	expectInvalidateProjectCache(t, m, pid)

	_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
		Project: pid, TaskIDs: []types.IDV7{t1, t2}, Completed: new(true), Actor: &actor,
	})
	require.NoError(t, err)
	assert.Equal(t, []string{
		`task.updated {"id":"` + t1.String() + `","parent_task":"` + parent.String() + `"}`,
		`task.updated {"id":"` + t2.String() + `","parent_task":"` + parent.String() + `"}`,
		`task.updated {"id":"` + parent.String() + `"}`,
	}, *events, "the parent once")
}

func Test_Instance_TaskFamily(t *testing.T) {
	pid := types.NewIDV7Random()

	t.Run("a top-level task gets its counts", func(t *testing.T) {
		tid := types.NewIDV7Random()
		i, m := getInstance(t)
		expectCountTaskComments(m, tid, 4)
		m.write.ExpectQuery("-- name: CountSubTasks").WithArgs(types.NewNullIDV7FromIDV7(&tid)).
			WillReturnRows(m.write.NewRows([]string{"sub_tasks_count", "sub_tasks_done_count"}).
				AddRow(int64(5), int64(2)))

		out, parent, err := i.TaskFamily(t.Context(), projects.Task{ID: tid, Project: pid})
		require.NoError(t, err)
		assert.Nil(t, parent)
		assert.Equal(t, int64(5), out.SubTasksCount)
		assert.Equal(t, int64(2), out.SubTasksDoneCount)
		assert.Equal(t, int64(4), out.CommentsCount)
	})

	t.Run("a sub-task gets its parent with its counts", func(t *testing.T) {
		tid, parent := types.NewIDV7Random(), types.NewIDV7Random()
		i, m := getInstance(t)
		now := time.Now().UTC()
		expectCountTaskComments(m, tid, 0)
		m.write.ExpectQuery("-- name: SelectTaskByID").WithArgs(parent).
			WillReturnRows(m.write.NewRows(taskSelectRowColumns).
				AddRow(parent, pid, types.NullIDV7{}, "Ship release 0.4",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace,
					int64(120), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false,
					int64(3), int64(3), int64(0)),
			)

		_, got, err := i.TaskFamily(t.Context(), projects.Task{
			ID: tid, Project: pid, ParentTask: types.NewNullIDV7FromIDV7(&parent),
		})
		require.NoError(t, err)
		assert.Equal(t, &projects.TaskParent{
			ID: parent, Number: 120, Name: "Ship release 0.4", SubTasksCount: 3, SubTasksDoneCount: 3,
		}, got)
	})
}

// captureLive records the live events published, as their type and the
// JSON of their data.
func captureLive(m mocks) *[]string {
	events := []string{}
	m.live.ExpectedCalls = nil
	m.live.On("Publish", mock.Anything, mock.Anything, mock.Anything).Run(func(args mock.Arguments) {
		e, _ := args.Get(2).(projectevents.Event)
		data, _ := json.Marshal(e.Data)
		events = append(events, e.Type+" "+string(data))
	}).Return(nil).Maybe()
	return &events
}

// expectSubTaskIDs stages SelectSubTaskIDs: the sub-tasks of `parent`.
func expectSubTaskIDs(m mocks, parent types.IDV7, ids ...types.IDV7) {
	expectIDs(m, "SelectSubTaskIDs", parent, ids...)
}

// expectArchiveTargets stages what archiving task `parent` reads first: its
// sub-tasks not archived, then those archived with it.
func expectArchiveTargets(m mocks, parent types.IDV7, unarchived, with []types.IDV7) {
	expectIDs(m, "SelectUnarchivedSubTaskIDs", parent, unarchived...)
	expectIDs(m, "SelectSubTaskIDsArchivedWith", parent, with...)
}

// expectArchivedWith stages what unarchiving task `parent` reads first:
// its sub-tasks archived with it.
func expectArchivedWith(m mocks, parent types.IDV7, ids ...types.IDV7) {
	expectIDs(m, "SelectSubTaskIDsArchivedWith", parent, ids...)
}

// expectIDs stages a query listing the ids of sub-tasks of `parent`.
func expectIDs(m mocks, query string, parent types.IDV7, ids ...types.IDV7) {
	rows := m.write.NewRows([]string{"id"})
	for _, id := range ids {
		rows.AddRow(id)
	}
	m.write.ExpectQuery("-- name: " + query).WithArgs(types.NewNullIDV7FromIDV7(&parent)).WillReturnRows(rows)
}

// expectBrokerTaskDeleted stages the TaskDeleted message of task `tid`.
func expectBrokerTaskDeleted(m mocks, tid, pid types.IDV7) {
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.TaskDeleted) bool { return msg.TaskID == tid && msg.ProjectID == pid }),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

// expectCountTaskComments stages CountTaskComments for task `tid`.
func expectCountTaskComments(m mocks, tid types.IDV7, n int64) {
	m.write.ExpectQuery("-- name: CountTaskComments").WithArgs(tid).
		WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(n))
}
