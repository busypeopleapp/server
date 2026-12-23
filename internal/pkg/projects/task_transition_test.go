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
	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

// expectSelectTaskStatusByID stages a single SelectTaskStatusByID
// lookup returning a status row. `fromTodo` and `after` are populated
// because the SQL `SELECT *` returns those columns — but the server
// no longer enforces them, so any value works.
func expectSelectTaskStatusByID(
	t testing.TB, m mocks,
	sid, pid types.IDV7,
	fromTodo bool,
	after []types.IDV7,
) {
	t.Helper()
	m.write.ExpectQuery("-- name: SelectTaskStatusOfProject").
		WithArgs(pid, sid).
		WillReturnRows(statusRow(m, sid, pid, fromTodo, after, false))
}

// statusRow is a status row of project `pid`.
func statusRow(m mocks, sid, pid types.IDV7, fromTodo bool, after []types.IDV7, completes bool) *pgxmock.Rows {
	now := time.Now().UTC()
	return m.write.NewRows(taskStatusColumns).
		AddRow(sid, types.NewNullIDV7FromIDV7(&pid), "X", after, fromTodo, pgtype.Text{}, now, now,
			pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, completes)
}

// Status transition flow-control (from_todo / after_statuses) is
// intentionally NOT enforced server-side — the frontend owns the
// policy. The validator here only checks that the target status
// exists and belongs to the same project.
func Test_Instance_TaskStatusTransition(t *testing.T) {
	pid := types.NewIDV7Random()
	tid := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("from todo to any target allowed regardless of from_todo flag", func(t *testing.T) {
		// Even with from_todo=false on the target, the transition is
		// accepted — the front decides whether to surface the option.
		i, m := getInstance(t)
		statusID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectLockTask(m, taskFixture{id: tid, project: pid, status: types.NullIDV7{}})
		expectSelectTaskStatusByID(t, m, statusID, pid, false, nil)
		// Leaves its old column (gap closed), goes on top of the new one.
		expectShift(m, pid, -1, 1, types.NewNullIDV7FromIDV7(&tid), types.NullIDV7{}, types.NullIDV7{})
		expectShift(
			m,
			pid,
			1,
			0,
			types.NewNullIDV7FromIDV7(&tid),
			types.NullIDV7{},
			types.NewNullIDV7FromIDV7(&statusID),
		)
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
				false, types.NewNullIDV7FromIDV7(&statusID),
				false, types.NullIDV7{},
				false, pgtype.Timestamptz{}, false, types.NullIDV7{}, false, pgtype.Int4{}, db.FromInt4(0), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T",
					types.NullIDV7{}, types.NewNullIDV7FromIDV7(&statusID),
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == tid }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		// The activity records the statuses left (todo) and reached.
		expectStatusActivity(m, tid, pid, actor, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&statusID))
		m.write.ExpectCommit()

		out, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Status: types.Patch[types.IDV7]{Set: true, Value: &statusID},
			Actor:  &actor,
		})
		require.NoError(t, err)
		assert.True(t, out.Status.Valid)
		assert.True(t, out.Activity.Valid, "the status activity, to open a thread on")
	})

	t.Run("transition allowed when current not in target.after_statuses", func(t *testing.T) {
		// Used to be the canonical rejection; now it's accepted.
		i, m := getInstance(t)
		fromID := types.NewIDV7Random()
		toID := types.NewIDV7Random()
		strangerID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectLockTask(m, taskFixture{id: tid, project: pid, status: types.NewNullIDV7FromIDV7(&fromID)})
		expectSelectTaskStatusByID(t, m, toID, pid, false, []types.IDV7{strangerID})
		// Leaves its old column (gap closed), goes on top of the new one.
		expectShift(
			m,
			pid,
			-1,
			1,
			types.NewNullIDV7FromIDV7(&tid),
			types.NullIDV7{},
			types.NewNullIDV7FromIDV7(&fromID),
		)
		expectShift(m, pid, 1, 0, types.NewNullIDV7FromIDV7(&tid), types.NullIDV7{}, types.NewNullIDV7FromIDV7(&toID))
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
				false, types.NewNullIDV7FromIDV7(&toID),
				false, types.NullIDV7{},
				false, pgtype.Timestamptz{}, false, types.NullIDV7{}, false, pgtype.Int4{}, db.FromInt4(0), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T",
					types.NullIDV7{}, types.NewNullIDV7FromIDV7(&toID),
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == tid }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate,
			"status")
		m.write.ExpectCommit()

		_, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Status: types.Patch[types.IDV7]{Set: true, Value: &toID},
			Actor:  &actor,
		})
		require.NoError(t, err)
	})

	t.Run("cross-project target rejected as not-found", func(t *testing.T) {
		// Cross-project status references stay rejected — data
		// integrity, not flow control. Surfaced as ErrNoSuchTaskStatus
		// so callers can't probe other projects' status ids.
		i, m := getInstance(t)
		toID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectLockTask(m, taskFixture{id: tid, project: pid, status: types.NullIDV7{}})
		// Not a status of the project: the lookup by project finds none.
		m.write.ExpectQuery("-- name: SelectTaskStatusOfProject").
			WithArgs(pid, toID).
			WillReturnError(db.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Status: types.Patch[types.IDV7]{Set: true, Value: &toID},
			Actor:  &actor,
		})
		require.ErrorIs(t, err, projects.ErrNoSuchTaskStatus)
	})

	t.Run("same status no-op skips status load", func(t *testing.T) {
		// current == target short-circuits before SelectTaskStatusByID.
		i, m := getInstance(t)
		sameID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectLockTask(m, taskFixture{id: tid, project: pid, status: types.NewNullIDV7FromIDV7(&sameID)})
		// No SelectTaskStatusByID expectation — validator short-circuits.
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
				false, types.NewNullIDV7FromIDV7(&sameID),
				false, types.NullIDV7{},
				false, pgtype.Timestamptz{}, false, types.NullIDV7{}, false, pgtype.Int4{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T",
					types.NullIDV7{}, types.NewNullIDV7FromIDV7(&sameID),
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == tid }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		// The status did not change: a plain update, no status activity.
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate)
		m.write.ExpectCommit()

		out, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Status: types.Patch[types.IDV7]{Set: true, Value: &sameID},
			Actor:  &actor,
		})
		require.NoError(t, err)
		assert.False(t, out.Activity.Valid)
	})
}

// Test_Instance_UpdateTask_ActivityDetails covers the per-field
// `details` discriminator emitted on every `update` activity row when
// a tracked column (status / due_date / assignee) changes. Sibling of
// Test_Instance_TaskStatusTransition which already pins the status-only
// case — this one focuses on the combined-edit and name-only branches.
func Test_Instance_UpdateTask_ActivityDetails(t *testing.T) {
	pid := types.NewIDV7Random()
	tid := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("name-only update falls back to a generic activity with no details", func(t *testing.T) {
		// No tracked field is set, so the catch-all generic `update`
		// activity is emitted (details NULL). No status validation runs.
		i, m := getInstance(t)
		newName := "Renamed"

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, db.FromString(newName), types.NullIDV7{},
				false, types.NullIDV7{},
				false, types.NullIDV7{},
				false, pgtype.Timestamptz{}, false, types.NullIDV7{}, false, pgtype.Int4{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, newName,
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == tid }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate)
		m.write.ExpectCommit()

		_, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Name:  &newName,
			Actor: &actor,
		})
		require.NoError(t, err)
	})

	t.Run("status + due_date + assignee emits one activity per field in declared order", func(t *testing.T) {
		// Combined edit: three tracked fields move in one PATCH, so
		// the activity feed gets three rows. The emission order is
		// the one [taskUpdateDetails] declares — status, due_date,
		// assignee — letting consumers rely on it for grouping.
		i, m := getInstance(t)
		statusID := types.NewIDV7Random()
		assigneeID := types.NewIDV7Random()
		due := now.Add(48 * time.Hour)

		m.write.ExpectBegin()
		// Status transition path: load current task, then load the
		// target status row to validate same-project constraint.
		expectLockTask(m, taskFixture{id: tid, project: pid, status: types.NullIDV7{}})
		expectSelectTaskStatusByID(t, m, statusID, pid, true, nil)
		// Leaves its old column (gap closed), goes on top of the new one.
		expectShift(m, pid, -1, 1, types.NewNullIDV7FromIDV7(&tid), types.NullIDV7{}, types.NullIDV7{})
		expectShift(
			m,
			pid,
			1,
			0,
			types.NewNullIDV7FromIDV7(&tid),
			types.NullIDV7{},
			types.NewNullIDV7FromIDV7(&statusID),
		)
		expectAssignees(m, assigneeID, tid)
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
				false, types.NewNullIDV7FromIDV7(&statusID),
				false, types.NewNullIDV7FromIDV7(&assigneeID),
				false, db.FromTime(due), false, types.NullIDV7{}, false, pgtype.Int4{}, db.FromInt4(0), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T",
					types.NewNullIDV7FromIDV7(&assigneeID),
					types.NewNullIDV7FromIDV7(&statusID),
					db.FromTime(due), pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == tid }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		// pgxmock matches expectations in registration order — pin the
		// `taskUpdateDetails` ordering by registering them in the same
		// sequence: status, due_date, assignee.
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate, "status")
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate, "due_date")
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate, "assignee")
		m.write.ExpectCommit()

		_, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Status:   types.Patch[types.IDV7]{Set: true, Value: &statusID},
			Assignee: types.Patch[types.IDV7]{Set: true, Value: &assigneeID},
			DueDate:  types.Patch[time.Time]{Set: true, Value: &due},
			Actor:    &actor,
		})
		require.NoError(t, err)
	})

	t.Run("nil actor still skips all activity emissions regardless of tracked fields set", func(t *testing.T) {
		// Seed flow: the nil-actor short-circuit lives in
		// `recordTaskUpdateActivities`, so even a "rich" PATCH with
		// three tracked fields produces zero project_activity rows.
		i, m := getInstance(t)
		statusID := types.NewIDV7Random()
		assigneeID := types.NewIDV7Random()
		due := now.Add(48 * time.Hour)

		m.write.ExpectBegin()
		expectLockTask(m, taskFixture{id: tid, project: pid, status: types.NullIDV7{}})
		expectSelectTaskStatusByID(t, m, statusID, pid, true, nil)
		// Leaves its old column (gap closed), goes on top of the new one.
		expectShift(m, pid, -1, 1, types.NewNullIDV7FromIDV7(&tid), types.NullIDV7{}, types.NullIDV7{})
		expectShift(
			m,
			pid,
			1,
			0,
			types.NewNullIDV7FromIDV7(&tid),
			types.NullIDV7{},
			types.NewNullIDV7FromIDV7(&statusID),
		)
		expectAssignees(m, assigneeID, tid)
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
				false, types.NewNullIDV7FromIDV7(&statusID),
				false, types.NewNullIDV7FromIDV7(&assigneeID),
				false, db.FromTime(due), false, types.NullIDV7{}, false, pgtype.Int4{}, db.FromInt4(0), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T",
					types.NewNullIDV7FromIDV7(&assigneeID),
					types.NewNullIDV7FromIDV7(&statusID),
					db.FromTime(due), pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == tid }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		// No InsertProjectActivity expectations — pgxmock fails if the
		// domain hits the table anyway.
		m.write.ExpectCommit()

		_, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Status:   types.Patch[types.IDV7]{Set: true, Value: &statusID},
			Assignee: types.Patch[types.IDV7]{Set: true, Value: &assigneeID},
			DueDate:  types.Patch[time.Time]{Set: true, Value: &due},
		})
		require.NoError(t, err)
	})
}

func Test_Instance_UpdateTask_Clear(t *testing.T) {
	pid := types.NewIDV7Random()
	tid := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("null status puts the task on top of the todo column without validating a target", func(t *testing.T) {
		i, m := getInstance(t)
		doing := types.NewIDV7Random()

		m.write.ExpectBegin()
		// No SelectTaskStatusByID: clearing is always allowed.
		expectLockTask(m, taskFixture{id: tid, project: pid, status: types.NewNullIDV7FromIDV7(&doing), position: 3})
		expectShift(m, pid, -1, 4, types.NewNullIDV7FromIDV7(&tid), types.NullIDV7{}, types.NewNullIDV7FromIDV7(&doing))
		expectShift(m, pid, 1, 0, types.NewNullIDV7FromIDV7(&tid), types.NullIDV7{}, types.NullIDV7{})
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
				true, types.NullIDV7{},
				false, types.NullIDV7{},
				false, pgtype.Timestamptz{}, false, types.NullIDV7{}, false, pgtype.Int4{}, db.FromInt4(0), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == tid }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate, "status")
		m.write.ExpectCommit()

		out, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Status: types.Patch[types.IDV7]{Set: true},
			Actor:  &actor,
		})
		require.NoError(t, err)
		assert.False(t, out.Status.Valid)
	})

	t.Run("null assignee and due date clear both columns", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
				false, types.NullIDV7{},
				true, types.NullIDV7{},
				true, pgtype.Timestamptz{}, false, types.NullIDV7{}, false, pgtype.Int4{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == tid }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate, "due_date")
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate, "assignee")
		m.write.ExpectCommit()

		out, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Assignee: types.Patch[types.IDV7]{Set: true},
			DueDate:  types.Patch[time.Time]{Set: true},
			Actor:    &actor,
		})
		require.NoError(t, err)
		assert.False(t, out.Assignee.Valid)
		assert.Nil(t, out.DueDate)
	})
}

// silence the unused-pgxmock warning when only AnyArg is referenced.
var _ = pgxmock.AnyArg
