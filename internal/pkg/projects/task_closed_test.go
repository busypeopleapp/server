package projects_test

import (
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
	"busypeople.tech/server/internal/pkg/integrationevents"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Instance_SetTaskClosed(t *testing.T) {
	pid, tid, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()
	// row is the task as SetTaskClosed returns it.
	row := func(m mocks, closed bool) *pgxmock.Rows {
		done := pgtype.Timestamptz{}
		if closed {
			done = pgtype.Timestamptz{Valid: true, Time: now}
		}
		return m.write.NewRows(taskRowColumns).AddRow(tid, pid, types.NullIDV7{}, "T",
			types.NullIDV7{}, types.NullIDV7{}, pgtype.Timestamptz{}, done, pgtype.Timestamptz{},
			types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace,
			int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, closed)
	}
	flags := func(m mocks, completed, closed bool) *pgxmock.Rows {
		return m.write.NewRows([]string{"completed", "closed", "archived"}).AddRow(completed, closed, false)
	}
	expectClosedMessage := func(m mocks, closed bool) {
		m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskCompleted) bool {
				return msg.TaskID == tid && msg.ProjectID == pid && msg.Closed && msg.Completed == closed
			}),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
	}

	for _, completed := range []bool{false, true} {
		name := "closing an open task records a close activity"
		if completed {
			name = "closing a completed task moves it to closed"
		}
		t.Run(name, func(t *testing.T) {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(tid).WillReturnRows(flags(m, completed, false))
			m.write.ExpectQuery("-- name: SetTaskClosed").
				WithArgs(true, types.NullIDV7{}, pgtype.Text{}, tid).
				WillReturnRows(row(m, true))
			expectClosedMessage(m, true)
			expectActivityTask(t, m, tid, pid, actor,
				repository.ProjectActivitySubjectTask, repository.ProjectActivityActionClose)
			m.write.ExpectCommit()
			expectInvalidateProjectCache(t, m, pid)

			closedTotal := testhelpers.WatchMetric(t, "bp_projects_tasks_closed_total")
			completedTotal := testhelpers.WatchMetric(t, "bp_projects_tasks_completed_total")
			out, err := i.SetTaskClosed(t.Context(), tid, true, &actor)
			require.NoError(t, err)
			closedTotal(1)
			completedTotal(0)
			assert.True(t, out.Closed)
			require.NotNil(t, out.CompletedAt, "a closed task is done")
			require.NoError(t, m.write.ExpectationsWereMet())
		})
	}

	t.Run("closing a closed task again counts nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(tid).WillReturnRows(flags(m, true, true))
		m.write.ExpectQuery("-- name: SetTaskClosed").
			WithArgs(true, types.NullIDV7{}, pgtype.Text{}, tid).
			WillReturnRows(row(m, true))
		expectClosedMessage(m, true)
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask, repository.ProjectActivityActionClose)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		closedTotal := testhelpers.WatchMetric(t, "bp_projects_tasks_closed_total")
		_, err := i.SetTaskClosed(t.Context(), tid, true, &actor)
		require.NoError(t, err)
		closedTotal(0)
	})

	t.Run("reopening a closed task records a close activity detailed reopened", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(tid).WillReturnRows(flags(m, true, true))
		m.write.ExpectQuery("-- name: SetTaskClosed").
			WithArgs(false, types.NullIDV7{}, pgtype.Text{}, tid).
			WillReturnRows(row(m, false))
		expectClosedMessage(m, false)
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask, repository.ProjectActivityActionClose,
			projects.ActivityDetailReopened)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.SetTaskClosed(t.Context(), tid, false, &actor)
		require.NoError(t, err)
		assert.False(t, out.Closed)
		assert.Nil(t, out.CompletedAt)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("reopening a task that is not closed changes and announces nothing", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(tid).WillReturnRows(flags(m, true, false))
		m.write.ExpectQuery("-- name: SelectTaskByID").WithArgs(tid).
			WillReturnRows(m.write.NewRows(taskSelectRowColumns).AddRow(tid, pid, types.NullIDV7{}, "T",
				types.NullIDV7{}, types.NullIDV7{}, pgtype.Timestamptz{}, pgtype.Timestamptz{Valid: true, Time: now},
				pgtype.Timestamptz{}, types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{},
				taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{},
				pgtype.Text{}, false, int64(0), int64(0), int64(0)))
		m.write.ExpectCommit()

		out, err := i.SetTaskClosed(t.Context(), tid, false, &actor)
		require.NoError(t, err)
		assert.False(t, out.Closed)
		require.NotNil(t, out.CompletedAt, "a completed task stays completed")
		m.broker.AssertNotCalled(t, "Publish", mock.Anything, mock.Anything, mock.Anything, mock.Anything)
		require.NoError(t, m.write.ExpectationsWereMet())
	})
}

func Test_Instance_SetTaskClosed_Integrations(t *testing.T) {
	pid, tid, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()
	i, m := getInstance(t)
	m.integrations.ExpectedCalls = nil
	m.integrations.On("Publish", mock.Anything, mock.Anything,
		mock.MatchedBy(func(c integrationevents.Change) bool {
			return c.Type == integrationevents.TaskUpdated && c.Object == tid &&
				assert.ObjectsAreEqual([]string{integrationevents.ChangeClosed}, c.Changes)
		}),
	).Return(nil).Once()

	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(tid).
		WillReturnRows(m.write.NewRows([]string{"completed", "closed", "archived"}).AddRow(false, false, false))
	m.write.ExpectQuery("-- name: SetTaskClosed").WithArgs(true, types.NullIDV7{}, pgtype.Text{}, tid).
		WillReturnRows(m.write.NewRows(taskRowColumns).AddRow(tid, pid, types.NullIDV7{}, "T",
			types.NullIDV7{}, types.NullIDV7{}, pgtype.Timestamptz{}, pgtype.Timestamptz{Valid: true, Time: now},
			pgtype.Timestamptz{}, types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{},
			taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{},
			pgtype.Text{}, true))
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.AnythingOfType("*messages.TaskCompleted"), mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
	expectActivityTask(t, m, tid, pid, actor,
		repository.ProjectActivitySubjectTask, repository.ProjectActivityActionClose)
	m.write.ExpectCommit()
	expectInvalidateProjectCache(t, m, pid)

	_, err := i.SetTaskClosed(t.Context(), tid, true, &actor)
	require.NoError(t, err)
}

func Test_Instance_CloseTaskWithSubTasks(t *testing.T) {
	pid, parent, sub, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()
	i, m := getInstance(t)
	events := captureLive(m)
	closedRow := func(id types.IDV7, of types.NullIDV7) *pgxmock.Rows {
		return m.write.NewRows(taskRowColumns).AddRow(id, pid, of, "T",
			types.NullIDV7{}, types.NullIDV7{},
			pgtype.Timestamptz{}, pgtype.Timestamptz{Valid: true, Time: now}, pgtype.Timestamptz{},
			types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace,
			int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, true)
	}

	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(parent).
		WillReturnRows(m.write.NewRows([]string{"completed", "closed", "archived"}).AddRow(false, false, false))
	expectIDs(m, "SelectOpenSubTaskIDs", parent, sub)
	m.write.ExpectQuery("-- name: SetTaskClosed").WithArgs(true, types.NullIDV7{}, pgtype.Text{}, parent).
		WillReturnRows(closedRow(parent, types.NullIDV7{}))
	expectActivityTask(t, m, parent, pid, actor,
		repository.ProjectActivitySubjectTask, repository.ProjectActivityActionClose)
	// The sub-task, in the same transaction, with its own activity.
	m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(sub).
		WillReturnRows(m.write.NewRows([]string{"completed", "closed", "archived"}).AddRow(false, false, false))
	m.write.ExpectQuery("-- name: SetTaskClosed").WithArgs(true, types.NullIDV7{}, pgtype.Text{}, sub).
		WillReturnRows(closedRow(sub, types.NewNullIDV7FromIDV7(&parent)))
	expectActivityTask(t, m, sub, pid, actor,
		repository.ProjectActivitySubjectSubTask, repository.ProjectActivityActionClose)
	m.broker.On("Publish", mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.TaskCompleted) bool { return msg.Closed && msg.Completed }), mock.Anything,
	).Return(types.NewIDV7Random(), nil).Twice()
	m.store.On("Delete", mock.Anything, mock.Anything).Return().Twice()
	m.write.ExpectCommit()

	out, err := i.CloseTaskWithSubTasks(t.Context(), parent, &actor)
	require.NoError(t, err)
	assert.True(t, out.Closed)
	assert.Equal(t, []string{
		`task.updated {"id":"` + parent.String() + `"}`,
		`task.updated {"id":"` + sub.String() + `","parent_task":"` + parent.String() + `"}`,
	}, *events, "the parent once: its own event covers its sub-tasks")
	require.NoError(t, m.write.ExpectationsWereMet())
}
