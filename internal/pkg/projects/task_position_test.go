package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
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

// taskFixture is the part of a task row that matters to ordering.
type taskFixture struct {
	id        types.IDV7
	project   types.IDV7
	parent    types.NullIDV7
	status    types.NullIDV7
	position  int32
	completed bool
	closed    bool
	archived  bool
	milestone types.NullIDV7
	sprint    pgtype.Int4
}

// expectSelectTask stages one SelectTaskByID returning `f`.
func expectSelectTask(m mocks, f taskFixture) {
	now := time.Now().UTC()
	completedAt, archivedAt := pgtype.Timestamptz{}, pgtype.Timestamptz{}
	if f.completed || f.closed {
		completedAt = db.FromTime(now)
	}
	if f.archived {
		archivedAt = db.FromTime(now)
	}
	m.write.ExpectQuery("-- name: SelectTaskByID").
		WithArgs(f.id).
		WillReturnRows(m.write.NewRows(taskSelectRowColumns).
			AddRow(f.id, f.project, f.parent, "T",
				types.NullIDV7{}, f.status,
				pgtype.Timestamptz{}, completedAt, archivedAt,
				types.NullIDV7{}, now, now, types.NullIDV7{}, f.position, f.milestone, taskWorkspace, int64(1), f.sprint, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, f.closed, int64(0), int64(0), int64(0)),
		)
}

// expectLockProject stages the project lock taken before any position change.
func expectLockProject(m mocks, pid types.IDV7) {
	m.write.ExpectExec("-- name: LockProjectTasks").
		WithArgs(pid).
		WillReturnResult(pgxmock.NewResult("SELECT", 1))
}

// expectLockTask stages lockTask: read the task, lock its project, read
// it again under the lock.
func expectLockTask(m mocks, f taskFixture) {
	expectSelectTask(m, f)
	expectLockProject(m, f.project)
	expectSelectTask(m, f)
}

// expectShift stages one ShiftTaskPositions call. The group is the
// sub-tasks of `parent` when valid, else the top-level tasks with `status`.
func expectShift(m mocks, pid types.IDV7, delta, from int32, exclude, parent, status types.NullIDV7) {
	m.write.ExpectExec("-- name: ShiftTaskPositions").
		WithArgs(delta, pid, from, exclude, parent, status).
		WillReturnResult(pgxmock.NewResult("UPDATE", 0))
}

// expectPlacement stages SetTaskPlacement for task `f` landing at
// (`status`, `position`) under its parent, returning the moved row.
func expectPlacement(m mocks, f taskFixture, status types.NullIDV7, position int32) {
	expectPlacementUnder(m, f, f.parent, status, position)
}

// expectPlacementUnder is [expectPlacement] with a new parent.
func expectPlacementUnder(m mocks, f taskFixture, parent, status types.NullIDV7, position int32) {
	now := time.Now().UTC()
	m.write.ExpectQuery("-- name: SetTaskPlacement").
		WithArgs(parent, status, position, types.NullIDV7{}, pgtype.Text{}, f.id).
		WillReturnRows(m.write.NewRows(taskRowColumns).
			AddRow(f.id, f.project, parent, "T",
				types.NullIDV7{}, status,
				pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
				types.NullIDV7{}, now, now, types.NullIDV7{}, position, types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
		)
}

// expectMovedEvents stages the TaskUpdated message and one update
// activity per detail for the moved task.
func expectMovedEvents(
	t testing.TB,
	m mocks,
	f taskFixture,
	actor types.IDV7,
	subject repository.ProjectActivitySubject,
	details ...string,
) {
	t.Helper()
	m.broker.On("Publish",
		mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == f.id }),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
	for _, d := range details {
		expectActivityTask(t, m, f.id, f.project, actor, subject, repository.ProjectActivityActionUpdate, d)
	}
}

func Test_Instance_MoveTask(t *testing.T) {
	pid := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	todo := types.NullIDV7{}

	t.Run("moving down in the same column lands right after the anchor", func(t *testing.T) {
		// todo column: [A, T, B, C] → T after C → [A, B, C, T].
		i, m := getInstance(t)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 1}
		anchor := taskFixture{id: types.NewIDV7Random(), project: pid, position: 3}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectSelectTask(m, anchor)
		// The anchor moves up once T leaves, so T lands at 3.
		expectShift(m, pid, -1, 2, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, todo)
		expectShift(m, pid, 1, 3, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, todo)
		expectPlacement(m, task, todo, 3)
		// Only the moved task gets an activity, and only for its position.
		expectMovedEvents(t, m, task, actor, repository.ProjectActivitySubjectTask, "position")
		m.write.ExpectCommit()

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, After: &anchor.id, Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, int32(3), out.Position)
	})

	t.Run("no anchor moves the task first", func(t *testing.T) {
		i, m := getInstance(t)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 2}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectShift(m, pid, -1, 3, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, todo)
		expectShift(m, pid, 1, 0, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, todo)
		expectPlacement(m, task, todo, 0)
		expectMovedEvents(t, m, task, actor, repository.ProjectActivitySubjectTask, "position")
		m.write.ExpectCommit()

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{Task: task.id, Actor: &actor})
		require.NoError(t, err)
		assert.Equal(t, int32(0), out.Position)
	})

	t.Run("moving to another column changes the status and logs only the status", func(t *testing.T) {
		i, m := getInstance(t)
		doingID := types.NewIDV7Random()
		doing := types.NewNullIDV7FromIDV7(&doingID)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 4}
		anchor := taskFixture{id: types.NewIDV7Random(), project: pid, status: doing, position: 0}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectSelectTaskStatusByID(t, m, doingID, pid, true, nil)
		expectSelectTask(m, anchor)
		expectShift(m, pid, -1, 5, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, todo)
		expectShift(m, pid, 1, 1, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, doing)
		expectPlacement(m, task, doing, 1)
		expectMovedEvents(t, m, task, actor, repository.ProjectActivitySubjectTask, "status")
		m.write.ExpectCommit()

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task:   task.id,
			Status: types.Patch[types.IDV7]{Set: true, Value: &doingID},
			After:  &anchor.id,
			Actor:  &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, doing, out.Status)
		assert.Equal(t, int32(1), out.Position)
	})

	t.Run("null status moves the task first in the todo column", func(t *testing.T) {
		i, m := getInstance(t)
		doneID := types.NewIDV7Random()
		done := types.NewNullIDV7FromIDV7(&doneID)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, status: done, position: 0}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectShift(m, pid, -1, 1, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, done)
		expectShift(m, pid, 1, 0, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, todo)
		expectPlacement(m, task, todo, 0)
		expectMovedEvents(t, m, task, actor, repository.ProjectActivitySubjectTask, "status")
		m.write.ExpectCommit()

		_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task:   task.id,
			Status: types.Patch[types.IDV7]{Set: true},
			Actor:  &actor,
		})
		require.NoError(t, err)
	})

	t.Run("a sub-task is ordered among its siblings, whatever their status", func(t *testing.T) {
		i, m := getInstance(t)
		parentID := types.NewIDV7Random()
		parent := types.NewNullIDV7FromIDV7(&parentID)
		doneID := types.NewIDV7Random()
		task := taskFixture{id: types.NewIDV7Random(), project: pid, parent: parent, position: 0}
		// The sibling has another status: still the same group.
		sibling := taskFixture{
			id: types.NewIDV7Random(), project: pid, parent: parent,
			status: types.NewNullIDV7FromIDV7(&doneID), position: 2,
		}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectSelectTask(m, sibling)
		expectShift(m, pid, -1, 1, types.NewNullIDV7FromIDV7(&task.id), parent, types.NullIDV7{})
		expectShift(m, pid, 1, 2, types.NewNullIDV7FromIDV7(&task.id), parent, types.NullIDV7{})
		expectPlacement(m, task, todo, 2)
		expectMovedEvents(t, m, task, actor, repository.ProjectActivitySubjectSubTask, "position")
		m.write.ExpectCommit()

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, After: &sibling.id, Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, int32(2), out.Position)
	})

	t.Run("an anchor in another column is rejected", func(t *testing.T) {
		i, m := getInstance(t)
		doingID := types.NewIDV7Random()
		task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 0}
		anchor := taskFixture{
			id: types.NewIDV7Random(), project: pid,
			status: types.NewNullIDV7FromIDV7(&doingID), position: 0,
		}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectSelectTask(m, anchor)
		m.write.ExpectRollback()

		_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, After: &anchor.id, Actor: &actor,
		})
		require.ErrorIs(t, err, projects.ErrInvalidTaskAnchor)
	})

	t.Run("the task itself as anchor is rejected", func(t *testing.T) {
		i, m := getInstance(t)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 1}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		m.write.ExpectRollback()

		_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, After: &task.id, Actor: &actor,
		})
		require.ErrorIs(t, err, projects.ErrInvalidTaskAnchor)
	})

	t.Run("a move that changes nothing emits nothing", func(t *testing.T) {
		// Already first in its column, moved first again.
		i, m := getInstance(t)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 0}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		m.write.ExpectCommit()

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{Task: task.id, Actor: &actor})
		require.NoError(t, err)
		assert.Equal(t, int32(0), out.Position)
	})

	t.Run("unknown task is ErrNoSuchTask", func(t *testing.T) {
		i, m := getInstance(t)
		tid := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskByID").WithArgs(tid).WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{Task: tid, Actor: &actor})
		require.ErrorIs(t, err, projects.ErrNoSuchTask)
	})
}

func Test_Instance_UpdateTask_SubTaskStatusKeepsPosition(t *testing.T) {
	// A sub-task's order only depends on its siblings, so changing its
	// status through PATCH locks the project but moves nothing.
	pid := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	parentID := types.NewIDV7Random()
	doneID := types.NewIDV7Random()
	now := time.Now().UTC()
	task := taskFixture{
		id: types.NewIDV7Random(), project: pid,
		parent: types.NewNullIDV7FromIDV7(&parentID), position: 2,
	}

	i, m := getInstance(t)
	m.write.ExpectBegin()
	expectLockTask(m, task)
	expectSelectTaskStatusByID(t, m, doneID, pid, true, nil)
	// No ShiftTaskPositions, and position stays unset (NULL ⇒ unchanged).
	m.write.ExpectQuery("-- name: UpdateTask").
		WithArgs(task.id, pgtype.Text{}, types.NullIDV7{},
			false, types.NewNullIDV7FromIDV7(&doneID),
			false, types.NullIDV7{},
			false, pgtype.Timestamptz{}, false, types.NullIDV7{}, false, pgtype.Int4{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(m.write.NewRows(taskRowColumns).
			AddRow(task.id, pid, task.parent, "T",
				types.NullIDV7{}, types.NewNullIDV7FromIDV7(&doneID),
				pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
				types.NullIDV7{}, now, now, types.NullIDV7{}, int32(2), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
		)
	expectMovedEvents(t, m, task, actor, repository.ProjectActivitySubjectSubTask, "status")
	m.write.ExpectCommit()

	out, err := i.UpdateTask(t.Context(), task.id, projects.UpdateTaskParams{
		Status: types.Patch[types.IDV7]{Set: true, Value: &doneID},
		Actor:  &actor,
	})
	require.NoError(t, err)
	assert.Equal(t, int32(2), out.Position)
}

// expectReopen stages the reopen run by a move with `Reopen`: the
// completion is cleared, TaskCompleted{false} is published and a
// `complete` activity recorded (detailed `reopened`), as
// SetTaskCompleted(false) does.
func expectReopen(t testing.TB, m mocks, f taskFixture, status types.NullIDV7, position int32, actor types.IDV7) {
	t.Helper()
	now := time.Now().UTC()
	m.write.ExpectQuery("-- name: SetTaskCompleted").
		WithArgs(f.id, false, types.NullIDV7{}, pgtype.Text{}).
		WillReturnRows(m.write.NewRows(taskRowColumns).
			AddRow(f.id, f.project, f.parent, "T",
				types.NullIDV7{}, status,
				pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
				types.NullIDV7{}, now, now, types.NullIDV7{}, position, types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
		)
	m.broker.On("Publish",
		mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.TaskCompleted) bool {
			return msg.TaskID == f.id && !msg.Completed && msg.Closed == f.closed
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
	action := repository.ProjectActivityActionComplete
	if f.closed {
		action = repository.ProjectActivityActionClose
	}
	expectActivityTask(
		t,
		m,
		f.id,
		f.project,
		actor,
		repository.ProjectActivitySubjectTask,
		action,
		projects.ActivityDetailReopened,
	)
}

func Test_Instance_MoveTask_Reopen(t *testing.T) {
	pid := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	doneID := types.NewIDV7Random()
	done := types.NewNullIDV7FromIDV7(&doneID)

	t.Run("moving a completed task to another column reopens it in the same transaction", func(t *testing.T) {
		i, m := getInstance(t)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, status: done, position: 2, completed: true}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectShift(m, pid, -1, 3, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, done)
		expectShift(m, pid, 1, 0, types.NewNullIDV7FromIDV7(&task.id), types.NullIDV7{}, types.NullIDV7{})
		expectPlacement(m, task, types.NullIDV7{}, 0)
		expectMovedEvents(t, m, task, actor, repository.ProjectActivitySubjectTask, "status")
		expectReopen(t, m, task, types.NullIDV7{}, 0, actor)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, Status: types.Patch[types.IDV7]{Set: true}, Reopen: true, Actor: &actor,
		})
		require.NoError(t, err)
		assert.Nil(t, out.CompletedAt)
		assert.False(t, out.Status.Valid)
	})

	t.Run("reopen without a change of place only reopens", func(t *testing.T) {
		// Already first in its column: no TaskUpdated, only the reopen.
		i, m := getInstance(t)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, status: done, position: 0, completed: true}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectReopen(t, m, task, done, 0, actor)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{Task: task.id, Reopen: true, Actor: &actor})
		require.NoError(t, err)
		assert.Nil(t, out.CompletedAt)
	})

	t.Run("reopening a closed task records a close activity detailed reopened", func(t *testing.T) {
		i, m := getInstance(t)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, status: done, position: 0, closed: true}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectReopen(t, m, task, done, 0, actor)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{Task: task.id, Reopen: true, Actor: &actor})
		require.NoError(t, err)
		assert.Nil(t, out.CompletedAt)
		assert.False(t, out.Closed)
	})

	t.Run("reopen on a task that is not completed does nothing more", func(t *testing.T) {
		i, m := getInstance(t)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 0}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		m.write.ExpectCommit()

		_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{Task: task.id, Reopen: true, Actor: &actor})
		require.NoError(t, err)
	})
}

// expectParentActivity stages the `parent` activity of a move of task
// `tid` under `parent` (invalid: made a task of its own).
func expectParentActivity(t testing.TB, m mocks, tid, pid, actor types.IDV7,
	subject repository.ProjectActivitySubject, parent types.NullIDV7,
) {
	t.Helper()
	detail := db.FromString(projects.ActivityDetailParent)
	m.write.ExpectQuery("-- name: InsertProjectActivity").
		WithArgs(actor, pid, subject, tid, repository.ProjectActivityActionUpdate, detail,
			types.NullIDV7{}, pgtype.Text{}, parent, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, types.NullIDV7{}, types.NullIDV7{}).
		WillReturnRows(m.write.NewRows(activityRowColumns).AddRow(
			types.NewIDV7Random(),
			types.NewNullIDV7FromIDV7(&actor), pid, subject, tid, repository.ProjectActivityActionUpdate,
			time.Now().
				UTC(),
			detail, types.NullIDV7{}, pgtype.Text{}, parent, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}),
		)
}

// expectPlanningLeftActivity stages the `update` activity of sub-task
// `tid` detailed `detail` (milestone or sprint), carrying the milestone or
// the sprint it left.
func expectPlanningLeftActivity(m mocks, tid, pid, actor types.IDV7, detail string,
	milestone types.NullIDV7, sprint pgtype.Int4,
) {
	subject, action := repository.ProjectActivitySubjectSubTask, repository.ProjectActivityActionUpdate
	m.write.ExpectQuery("-- name: InsertProjectActivity").
		WithArgs(actor, pid, subject, tid, action, db.FromString(detail),
			types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, milestone, sprint, types.NullIDV7{}, types.NullIDV7{}).
		WillReturnRows(m.write.NewRows(activityRowColumns).AddRow(
			types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&actor), pid, subject, tid, action,
			time.Now().UTC(), db.FromString(detail), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{},
			types.NullIDV7{}, milestone, db.FromString("Beta"), sprint, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}),
		)
}

// expectTaskUpdatedMessage stages the TaskUpdated broker message of task `tid`.
func expectTaskUpdatedMessage(m mocks, tid types.IDV7) {
	m.broker.On("Publish",
		mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == tid }),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

// expectCountSubTasks stages CountSubTasksOfTask for task `tid`.
func expectCountSubTasks(m mocks, tid types.IDV7, n int64) {
	m.write.ExpectQuery("-- name: CountSubTasksOfTask").
		WithArgs(types.NewNullIDV7FromIDV7(&tid)).
		WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(n))
}

func Test_Instance_MoveTask_Parent(t *testing.T) {
	pid := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	todo := types.NullIDV7{}

	t.Run("a task moved under a parent joins its sub-tasks, and both get told", func(t *testing.T) {
		i, m := getInstance(t)
		events := captureLive(m)
		parent := taskFixture{id: types.NewIDV7Random(), project: pid, position: 0}
		parentRef := types.NewNullIDV7FromIDV7(&parent.id)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 2}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectSelectTask(m, parent)
		expectCountSubTasks(m, task.id, 0)
		exclude := types.NewNullIDV7FromIDV7(&task.id)
		expectShift(m, pid, -1, 3, exclude, types.NullIDV7{}, todo)
		expectShift(m, pid, 1, 0, exclude, parentRef, types.NullIDV7{})
		expectPlacementUnder(m, task, parentRef, todo, 0)
		expectTaskUpdatedMessage(m, task.id)
		// The parent change is the activity: no position one with it.
		expectParentActivity(t, m, task.id, pid, actor, repository.ProjectActivitySubjectSubTask, parentRef)
		m.write.ExpectCommit()

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, Parent: types.Patch[types.IDV7]{Set: true, Value: &parent.id}, Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, parentRef, out.ParentTask)
		assert.Equal(t, []string{
			`task.updated {"id":"` + task.id.String() + `","parent_task":"` + parent.id.String() + `"}`,
			`task.updated {"id":"` + parent.id.String() + `"}`,
		}, *events)
	})

	t.Run("a task moved under a parent logs the milestone and sprint it leaves", func(t *testing.T) {
		i, m := getInstance(t)
		captureLive(m)
		parent := taskFixture{id: types.NewIDV7Random(), project: pid, position: 0}
		parentRef := types.NewNullIDV7FromIDV7(&parent.id)
		milestone := types.NewIDV7Random()
		task := taskFixture{
			id: types.NewIDV7Random(), project: pid, position: 0,
			milestone: types.NewNullIDV7FromIDV7(&milestone), sprint: db.FromInt4(3),
		}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		expectSelectTask(m, parent)
		expectCountSubTasks(m, task.id, 0)
		exclude := types.NewNullIDV7FromIDV7(&task.id)
		expectShift(m, pid, -1, 1, exclude, types.NullIDV7{}, todo)
		expectShift(m, pid, 1, 0, exclude, parentRef, types.NullIDV7{})
		expectPlacementUnder(m, task, parentRef, todo, 0)
		expectTaskUpdatedMessage(m, task.id)
		expectParentActivity(t, m, task.id, pid, actor, repository.ProjectActivitySubjectSubTask, parentRef)
		expectPlanningLeftActivity(m, task.id, pid, actor, "milestone", task.milestone, pgtype.Int4{})
		expectPlanningLeftActivity(m, task.id, pid, actor, "sprint", types.NullIDV7{}, db.FromInt4(3))
		m.write.ExpectCommit()

		_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, Parent: types.Patch[types.IDV7]{Set: true, Value: &parent.id}, Actor: &actor,
		})
		require.NoError(t, err)
		require.NoError(t, m.write.ExpectationsWereMet())
	})

	t.Run("a sub-task made a task of its own leaves its parent, which gets told", func(t *testing.T) {
		i, m := getInstance(t)
		events := captureLive(m)
		parentID := types.NewIDV7Random()
		parentRef := types.NewNullIDV7FromIDV7(&parentID)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, parent: parentRef, position: 1}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		exclude := types.NewNullIDV7FromIDV7(&task.id)
		expectShift(m, pid, -1, 2, exclude, parentRef, types.NullIDV7{})
		expectShift(m, pid, 1, 0, exclude, types.NullIDV7{}, todo)
		expectPlacementUnder(m, task, types.NullIDV7{}, todo, 0)
		expectTaskUpdatedMessage(m, task.id)
		expectParentActivity(t, m, task.id, pid, actor, repository.ProjectActivitySubjectTask, types.NullIDV7{})
		m.write.ExpectCommit()

		out, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, Parent: types.Patch[types.IDV7]{Set: true}, Actor: &actor,
		})
		require.NoError(t, err)
		assert.False(t, out.ParentTask.Valid)
		assert.Equal(t, []string{
			`task.updated {"id":"` + task.id.String() + `"}`,
			`task.updated {"id":"` + parentID.String() + `"}`,
		}, *events)
	})

	t.Run("a sub-task moved to another parent with a status logs both", func(t *testing.T) {
		i, m := getInstance(t)
		events := captureLive(m)
		oldID := types.NewIDV7Random()
		oldRef := types.NewNullIDV7FromIDV7(&oldID)
		parent := taskFixture{id: types.NewIDV7Random(), project: pid, position: 4}
		newRef := types.NewNullIDV7FromIDV7(&parent.id)
		doingID := types.NewIDV7Random()
		doing := types.NewNullIDV7FromIDV7(&doingID)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, parent: oldRef, position: 0}
		sibling := taskFixture{id: types.NewIDV7Random(), project: pid, parent: newRef, position: 1}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		// A sub-task has no sub-tasks: no count.
		expectSelectTask(m, parent)
		expectSelectTaskStatusByID(t, m, doingID, pid, true, nil)
		expectSelectTask(m, sibling)
		exclude := types.NewNullIDV7FromIDV7(&task.id)
		expectShift(m, pid, -1, 1, exclude, oldRef, types.NullIDV7{})
		expectShift(m, pid, 1, 2, exclude, newRef, types.NullIDV7{})
		expectPlacementUnder(m, task, newRef, doing, 2)
		expectTaskUpdatedMessage(m, task.id)
		expectParentActivity(t, m, task.id, pid, actor, repository.ProjectActivitySubjectSubTask, newRef)
		expectActivityTask(t, m, task.id, pid, actor, repository.ProjectActivitySubjectSubTask,
			repository.ProjectActivityActionUpdate, "status")
		m.write.ExpectCommit()

		_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task:   task.id,
			Parent: types.Patch[types.IDV7]{Set: true, Value: &parent.id},
			Status: types.Patch[types.IDV7]{Set: true, Value: &doingID},
			After:  &sibling.id,
			Actor:  &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, []string{
			`task.updated {"id":"` + task.id.String() + `","parent_task":"` + parent.id.String() + `"}`,
			`task.updated {"id":"` + oldID.String() + `"}`,
			`task.updated {"id":"` + parent.id.String() + `"}`,
		}, *events)
	})

	t.Run("its current parent changes nothing", func(t *testing.T) {
		i, m := getInstance(t)
		parentID := types.NewIDV7Random()
		task := taskFixture{
			id: types.NewIDV7Random(), project: pid, parent: types.NewNullIDV7FromIDV7(&parentID), position: 0,
		}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		m.write.ExpectCommit()

		_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, Parent: types.Patch[types.IDV7]{Set: true, Value: &parentID}, Actor: &actor,
		})
		require.NoError(t, err)
	})

	otherProject := types.NewIDV7Random()
	topID := types.NewIDV7Random()
	for _, tc := range []struct {
		name   string
		parent *taskFixture // nil: the parent does not exist
		subs   int64        // the moved task's sub-tasks, -1 when not counted
		want   error
	}{
		{name: "an unknown parent", subs: -1, want: projects.ErrNoSuchTask},
		{
			name: "a parent of another project", subs: -1, want: projects.ErrNoSuchTask,
			parent: &taskFixture{id: types.NewIDV7Random(), project: otherProject},
		},
		{
			name: "a sub-task as parent", subs: -1, want: projects.ErrSubTaskNesting,
			parent: &taskFixture{id: types.NewIDV7Random(), project: pid, parent: types.NewNullIDV7FromIDV7(&topID)},
		},
		{
			name: "an archived parent", subs: -1, want: projects.ErrParentArchived,
			parent: &taskFixture{id: types.NewIDV7Random(), project: pid, archived: true},
		},
		{
			name: "a task with sub-tasks", subs: 2, want: projects.ErrTaskHasSubTasks,
			parent: &taskFixture{id: types.NewIDV7Random(), project: pid},
		},
	} {
		t.Run(tc.name+" is refused", func(t *testing.T) {
			i, m := getInstance(t)
			task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 0}
			parentID := types.NewIDV7Random()

			m.write.ExpectBegin()
			expectLockTask(m, task)
			if tc.parent == nil {
				m.write.ExpectQuery("-- name: SelectTaskByID").WithArgs(parentID).WillReturnError(pgx.ErrNoRows)
			} else {
				parentID = tc.parent.id
				expectSelectTask(m, *tc.parent)
			}
			if tc.subs >= 0 {
				expectCountSubTasks(m, task.id, tc.subs)
			}
			m.write.ExpectRollback()

			_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
				Task: task.id, Parent: types.Patch[types.IDV7]{Set: true, Value: &parentID}, Actor: &actor,
			})
			require.ErrorIs(t, err, tc.want)
		})
	}

	t.Run("the task itself as parent is refused", func(t *testing.T) {
		i, m := getInstance(t)
		task := taskFixture{id: types.NewIDV7Random(), project: pid, position: 0}

		m.write.ExpectBegin()
		expectLockTask(m, task)
		m.write.ExpectRollback()

		_, err := i.MoveTask(t.Context(), projects.MoveTaskParams{
			Task: task.id, Parent: types.Patch[types.IDV7]{Set: true, Value: &task.id}, Actor: &actor,
		})
		require.ErrorIs(t, err, projects.ErrTaskOwnParent)
	})
}
