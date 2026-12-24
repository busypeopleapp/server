package projects_test

import (
	"encoding/json"
	"fmt"
	"strings"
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
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// expectInvalidateProjectCache stages the post-commit `project:id:*`
// cache invalidation that every task lifecycle event (create / delete
// / complete / archive) issues so OpenedTasksCount() refreshes on the
// next Get.
func expectInvalidateProjectCache(t testing.TB, m mocks, pid types.IDV7) {
	t.Helper()
	m.store.On("Delete", mock.Anything,
		fmt.Sprintf("project:id:%s", pid.String()),
	).Return().Once()
}

// taskRowColumns matches RETURNING * for Insert / Update / SetTask...
// — every mutation query that returns a plain `repository.Task`.
// Brittle on schema drift by design.
var taskRowColumns = []string{
	"id", "project", "parent_task", "name",
	"assignee", "status", "due_date", "completed_at", "archived_at",
	"created_by", "created_at", "updated_at", "description_document",
	"position", "milestone", "workspace", "number", "sprint",
	"created_via_app", "created_via_app_name", "updated_via_app", "updated_via_app_name", "closed",
}

// taskSelectRowColumns extends taskRowColumns with the
// `sub_tasks_count` correlated-subquery column that SelectTaskByID
// projects alongside the table row.
var taskSelectRowColumns = append(
	append([]string{}, taskRowColumns...),
	"sub_tasks_count",
	"sub_tasks_done_count",
	"comments_count",
)

// taskListColumns extends taskSelectRowColumns with the COUNT(1) OVER()
// window value used by SelectTasks for paginated totals, and whether
// the row matches the filters.
var taskListColumns = append(append([]string{}, taskSelectRowColumns...), "full_count", "matches")

func expectBrokerTaskCreated(t testing.TB, m mocks, tid, pid types.IDV7) {
	t.Helper()
	m.broker.On("Publish",
		mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.TaskCreated) bool {
			return msg.TaskID == tid && msg.ProjectID == pid
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
}

func expectActivityTask(t testing.TB, m mocks, tid, pid, actor types.IDV7,
	subject repository.ProjectActivitySubject, action repository.ProjectActivityAction,
	details ...string,
) {
	t.Helper()
	// Variadic `details` keeps existing callers (which leave the
	// discriminator NULL) source-compatible while letting update-path
	// tests pin the "status" / "due_date" / "assignee" detail values.
	detailArg := pgtype.Text{}
	if len(details) > 0 {
		detailArg = pgtype.Text{String: details[0], Valid: true}
	}
	// A status change records the statuses left and reached
	// (expectStatusActivity pins them); other activities none.
	var statusFrom, statusTo any = types.NullIDV7{}, types.NullIDV7{}
	if len(details) > 0 && details[0] == "status" {
		statusFrom, statusTo = pgxmock.AnyArg(), pgxmock.AnyArg()
	}
	m.write.ExpectQuery("-- name: InsertProjectActivity").
		WithArgs(actor, pid, subject, tid, action, detailArg, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, statusFrom, statusTo).
		WillReturnRows(m.write.NewRows([]string{
			"id",
			"user",
			"project",
			"subject",
			"subject_id",
			"action",
			"created_at",
			"details",
			"via_app",
			"via_app_name",
			"parent",
			"thread",
			"previous_milestone",
			"previous_milestone_name",
			"previous_sprint",
			"status_from",
			"status_from_name",
			"status_to",
			"status_to_name",
		}).AddRow(
			types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&actor), pid, subject, tid, action,
			time.Now().
				UTC(),
			detailArg, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}),
		)
}

// expectStatusActivity expects the `status` update activity of task
// `tid`, from status `from` to `to` (zero for todo).
func expectStatusActivity(m mocks, tid, pid, actor types.IDV7, from, to types.NullIDV7) {
	m.write.ExpectQuery("-- name: InsertProjectActivity").
		WithArgs(actor, pid, repository.ProjectActivitySubjectTask, tid, repository.ProjectActivityActionUpdate,
			db.FromString("status"), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{},
			types.NullIDV7{}, pgtype.Int4{}, from, to).
		WillReturnRows(m.write.NewRows([]string{
			"id", "user", "project", "subject", "subject_id", "action", "created_at", "details", "via_app",
			"via_app_name", "parent", "thread", "previous_milestone", "previous_milestone_name", "previous_sprint",
			"status_from", "status_from_name", "status_to", "status_to_name",
		}).AddRow(types.NewIDV7Random(), types.NewNullIDV7FromIDV7(&actor), pid, repository.ProjectActivitySubjectTask,
			tid, repository.ProjectActivityActionUpdate, time.Now().UTC(), db.FromString("status"), types.NullIDV7{},
			pgtype.Text{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Text{}, pgtype.Int4{},
			from, pgtype.Text{}, to, db.FromString("Doing")))
}

func Test_Instance_CreateTask(t *testing.T) {
	pid := types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("happy path top-level task with actor records activity", func(t *testing.T) {
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		newTID := types.NewIDV7Random()

		m.write.ExpectBegin()
		// The new task goes on top of the todo column: lock, then shift it.
		expectClaimTaskNumber(m, pid)
		expectLockProject(m, pid)
		expectShift(m, pid, 1, 0, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{})
		m.write.ExpectQuery("-- name: InsertTask").
			WithArgs(pid, "Build",
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{},
				pgtype.Timestamptz{}, types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, pgtype.Int4{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(newTID, pid, types.NullIDV7{}, "Build",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NewNullIDV7FromIDV7(&actor),
					now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		expectBrokerTaskCreated(t, m, newTID, pid)
		expectActivityTask(t, m, newTID, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionCreate)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		created := testhelpers.WatchMetric(t, "bp_projects_tasks_created_total")
		out, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project: pid,
			Name:    "Build",
			Actor:   &actor,
		})
		require.NoError(t, err)
		created(1)
		assert.Equal(t, newTID, out.ID)
		assert.False(t, out.IsSubTask())
	})

	t.Run("nil actor skips activity", func(t *testing.T) {
		// Seed flow: actor unknown → no activity row, but the broker
		// event is still emitted (consumers care regardless of actor).
		i, m := getInstance(t)
		newTID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectClaimTaskNumber(m, pid)
		expectLockProject(m, pid)
		expectShift(m, pid, 1, 0, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{})
		m.write.ExpectQuery("-- name: InsertTask").
			WithArgs(pid, "Seed",
				types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{},
				pgtype.Timestamptz{}, types.NullIDV7{}, types.NullIDV7{}, pgtype.Int4{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(newTID, pid, types.NullIDV7{}, "Seed",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		expectBrokerTaskCreated(t, m, newTID, pid)
		// no activity expectation — recordTaskActivity must skip when actor is nil
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project: pid,
			Name:    "Seed",
		})
		require.NoError(t, err)
	})

	t.Run("sub-task records sub_task subject", func(t *testing.T) {
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		parentTID := types.NewIDV7Random()
		newTID := types.NewIDV7Random()

		m.write.ExpectBegin()
		// validateTaskParent reads the parent first.
		m.write.ExpectQuery("-- name: SelectTaskByID").
			WithArgs(parentTID).
			WillReturnRows(m.write.NewRows(taskSelectRowColumns).
				AddRow(parentTID, pid, types.NullIDV7{}, "Parent",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(0), int64(0), int64(0)),
			)
		// A new sub-task goes on top of its siblings.
		expectClaimTaskNumber(m, pid)
		expectLockProject(m, pid)
		expectShift(m, pid, 1, 0, types.NullIDV7{}, types.NewNullIDV7FromIDV7(&parentTID), types.NullIDV7{})
		m.write.ExpectQuery("-- name: InsertTask").
			WithArgs(pid, "Sub",
				types.NewNullIDV7FromIDV7(&parentTID),
				types.NullIDV7{},
				types.NullIDV7{}, types.NullIDV7{},
				pgtype.Timestamptz{}, types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, pgtype.Int4{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(newTID, pid, types.NewNullIDV7FromIDV7(&parentTID), "Sub",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NewNullIDV7FromIDV7(&actor),
					now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		expectBrokerTaskCreated(t, m, newTID, pid)
		expectActivityTask(t, m, newTID, pid, actor,
			repository.ProjectActivitySubjectSubTask,
			repository.ProjectActivityActionCreate)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project:    pid,
			Name:       "Sub",
			ParentTask: &parentTID,
			Actor:      &actor,
		})
		require.NoError(t, err)
		assert.True(t, out.IsSubTask())
	})

	t.Run("a sub-task created last goes after its siblings", func(t *testing.T) {
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		parentTID := types.NewIDV7Random()
		newTID := types.NewIDV7Random()

		m.write.ExpectBegin()
		// validateTaskParent reads the parent first.
		m.write.ExpectQuery("-- name: SelectTaskByID").
			WithArgs(parentTID).
			WillReturnRows(m.write.NewRows(taskSelectRowColumns).
				AddRow(parentTID, pid, types.NullIDV7{}, "Parent",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(0), int64(0), int64(0)),
			)
		// Last: no shift, it takes the position after its 2 siblings.
		expectClaimTaskNumber(m, pid)
		expectLockProject(m, pid)
		m.write.ExpectQuery("-- name: CountTaskGroup").
			WithArgs(pid, types.NewNullIDV7FromIDV7(&parentTID), types.NullIDV7{}).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int32(2)))
		m.write.ExpectQuery("-- name: InsertTask").
			WithArgs(pid, "Sub",
				types.NewNullIDV7FromIDV7(&parentTID),
				types.NullIDV7{},
				types.NullIDV7{}, types.NullIDV7{},
				pgtype.Timestamptz{}, types.NewNullIDV7FromIDV7(&actor), types.NullIDV7{}, pgtype.Int4{}, taskWorkspace, int64(1), db.FromInt4(2), types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(newTID, pid, types.NewNullIDV7FromIDV7(&parentTID), "Sub",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NewNullIDV7FromIDV7(&actor),
					now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		expectBrokerTaskCreated(t, m, newTID, pid)
		expectActivityTask(t, m, newTID, pid, actor,
			repository.ProjectActivitySubjectSubTask,
			repository.ProjectActivityActionCreate)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project:    pid,
			Name:       "Sub",
			ParentTask: &parentTID,
			Actor:      &actor,
			Last:       true,
		})
		require.NoError(t, err)
		assert.True(t, out.IsSubTask())
	})

	t.Run("parent in different project rejected", func(t *testing.T) {
		i, m := getInstance(t)
		parentTID := types.NewIDV7Random()
		otherProject := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskByID").
			WithArgs(parentTID).
			WillReturnRows(m.write.NewRows(taskSelectRowColumns).
				AddRow(parentTID, otherProject, types.NullIDV7{}, "P",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(0), int64(0), int64(0)),
			)
		m.write.ExpectRollback()

		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project:    pid,
			Name:       "Sub",
			ParentTask: &parentTID,
		})
		require.ErrorIs(t, err, projects.ErrParentTaskMismatch)
	})

	t.Run("two-level nesting rejected", func(t *testing.T) {
		// Parent already has a parent → would create a second nesting
		// level. The schema doesn't enforce this; the domain layer does.
		i, m := getInstance(t)
		parentTID := types.NewIDV7Random()
		grandparentTID := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskByID").
			WithArgs(parentTID).
			WillReturnRows(m.write.NewRows(taskSelectRowColumns).
				AddRow(parentTID, pid, types.NewNullIDV7FromIDV7(&grandparentTID), "P",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(0), int64(0), int64(0)),
			)
		m.write.ExpectRollback()

		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project:    pid,
			Name:       "Sub",
			ParentTask: &parentTID,
		})
		require.ErrorIs(t, err, projects.ErrSubTaskNesting)
	})

	t.Run("empty name rejected", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project: pid, Name: "",
		})
		require.ErrorIs(t, err, projects.ErrInvalidTaskName)
	})

	t.Run("name longer than MaxTaskNameLength rejected", func(t *testing.T) {
		// Mirrors the VARCHAR(256) column type — the domain guard runs
		// before the SQL would otherwise blow up with a 22001.
		i, _ := getInstance(t)
		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project: pid,
			Name:    strings.Repeat("a", projects.MaxTaskNameLength+1),
		})
		require.ErrorIs(t, err, projects.ErrInvalidTaskName)
	})
}

func Test_Instance_UpdateTask_NameValidation(t *testing.T) {
	// UpdateTask is otherwise covered by Test_Instance_TaskStatusTransition;
	// this exercises the name guard specifically. Both branches fail
	// before any DB call, so no pgxmock expectations are needed.
	tid := types.NewIDV7Random()

	t.Run("empty name rejected", func(t *testing.T) {
		i, _ := getInstance(t)
		empty := ""
		_, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Name: &empty,
		})
		require.ErrorIs(t, err, projects.ErrInvalidTaskName)
	})

	t.Run("name longer than MaxTaskNameLength rejected", func(t *testing.T) {
		i, _ := getInstance(t)
		tooLong := strings.Repeat("a", projects.MaxTaskNameLength+1)
		_, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Name: &tooLong,
		})
		require.ErrorIs(t, err, projects.ErrInvalidTaskName)
	})
}

func Test_Instance_SetTaskCompleted(t *testing.T) {
	pid := types.NewIDV7Random()
	tid := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	now := time.Now().UTC()

	for _, already := range []bool{false, true} {
		t.Run(fmt.Sprintf("already completed: %t", already), func(t *testing.T) {
			delta := 1.0
			if already {
				delta = 0
			}
			i, m := getInstance(t)

			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(tid).
				WillReturnRows(m.write.NewRows([]string{"completed", "closed", "archived"}).
					AddRow(already, false, false))
			m.write.ExpectQuery("-- name: SetTaskCompleted").
				WithArgs(tid, true, types.NullIDV7{}, pgtype.Text{}).
				WillReturnRows(m.write.NewRows(taskRowColumns).
					AddRow(tid, pid, types.NullIDV7{}, "T",
						types.NullIDV7{}, types.NullIDV7{},
						pgtype.Timestamptz{},
						pgtype.Timestamptz{Valid: true, Time: now},
						pgtype.Timestamptz{},
						types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
				)
			m.broker.On("Publish",
				mock.Anything, broker.ChannelNormal,
				mock.MatchedBy(func(msg *messages.TaskCompleted) bool {
					return msg.TaskID == tid && msg.Completed
				}),
				mock.Anything,
			).Return(types.NewIDV7Random(), nil).Once()
			expectActivityTask(t, m, tid, pid, actor,
				repository.ProjectActivitySubjectTask,
				repository.ProjectActivityActionComplete)
			m.write.ExpectCommit()
			expectInvalidateProjectCache(t, m, pid)

			completed := testhelpers.WatchMetric(t, "bp_projects_tasks_completed_total")
			out, err := i.SetTaskCompleted(t.Context(), tid, true, &actor)
			require.NoError(t, err)
			completed(delta)
			require.NotNil(t, out.CompletedAt)
		})
	}
}

func Test_Instance_SetTaskArchived(t *testing.T) {
	pid := types.NewIDV7Random()
	tid := types.NewIDV7Random()
	actor := types.NewIDV7Random()
	now := time.Now().UTC()

	for _, already := range []bool{false, true} {
		t.Run(fmt.Sprintf("already archived: %t", already), func(t *testing.T) {
			delta := 1.0
			if already {
				delta = 0
			}
			i, m := getInstance(t)

			m.write.ExpectBegin()
			m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(tid).
				WillReturnRows(m.write.NewRows([]string{"completed", "closed", "archived"}).
					AddRow(false, false, already))
			expectArchiveTargets(m, tid, nil, nil)
			m.write.ExpectQuery("-- name: SetTaskArchived").
				WithArgs(tid, true, types.NullIDV7{}, pgtype.Text{}).
				WillReturnRows(m.write.NewRows(taskRowColumns).
					AddRow(tid, pid, types.NullIDV7{}, "T",
						types.NullIDV7{}, types.NullIDV7{},
						pgtype.Timestamptz{}, pgtype.Timestamptz{},
						pgtype.Timestamptz{Valid: true, Time: now},
						types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
				)
			m.broker.On("Publish",
				mock.Anything, broker.ChannelNormal,
				mock.MatchedBy(func(msg *messages.TaskArchived) bool {
					return msg.TaskID == tid && msg.Archived
				}),
				mock.Anything,
			).Return(types.NewIDV7Random(), nil).Once()
			expectActivityTask(t, m, tid, pid, actor,
				repository.ProjectActivitySubjectTask,
				repository.ProjectActivityActionArchive)
			m.write.ExpectCommit()
			expectInvalidateProjectCache(t, m, pid)

			archived := testhelpers.WatchMetric(t, "bp_projects_tasks_archived_total")
			out, err := i.SetTaskArchived(t.Context(), tid, true, &actor)
			require.NoError(t, err)
			archived(delta)
			require.NotNil(t, out.ArchivedAt)
			assert.True(t, out.Activity.Valid, "the archive activity, to open a thread on")
		})
	}

	t.Run("unarchiving records an archive activity detailed unarchived", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskFlags").WithArgs(tid).
			WillReturnRows(m.write.NewRows([]string{"completed", "closed", "archived"}).AddRow(false, false, true))
		expectArchivedWith(m, tid)
		m.write.ExpectQuery("-- name: SetTaskArchived").
			WithArgs(tid, false, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1),
					pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskArchived) bool { return msg.TaskID == tid && !msg.Archived }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectActivityTask(t, m, tid, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionArchive,
			projects.ActivityDetailUnarchived)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.SetTaskArchived(t.Context(), tid, false, &actor)
		require.NoError(t, err)
		assert.Nil(t, out.ArchivedAt)
		assert.True(t, out.Activity.Valid)
	})
}

func Test_Instance_DeleteTask(t *testing.T) {
	pid := types.NewIDV7Random()
	tid := types.NewIDV7Random()
	actor := types.NewIDV7Random()

	i, m := getInstance(t)

	m.write.ExpectBegin()
	expectLockTask(m, taskFixture{id: tid, project: pid, position: 2})
	expectSubTaskIDs(m, tid)
	m.write.ExpectExec("-- name: DeleteTask").
		WithArgs(tid).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	// The tasks below it in the todo column move up by one.
	expectShift(m, pid, -1, 3, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{})
	m.broker.On("Publish",
		mock.Anything, broker.ChannelNormal,
		mock.MatchedBy(func(msg *messages.TaskDeleted) bool {
			return msg.TaskID == tid && msg.ProjectID == pid
		}),
		mock.Anything,
	).Return(types.NewIDV7Random(), nil).Once()
	expectActivityTask(t, m, tid, pid, actor,
		repository.ProjectActivitySubjectTask,
		repository.ProjectActivityActionDelete)
	m.write.ExpectCommit()
	expectInvalidateProjectCache(t, m, pid)

	err := i.DeleteTask(t.Context(), tid, &actor)
	require.NoError(t, err)
}

func Test_Instance_GetTask(t *testing.T) {
	// Single-task GET path: covers `taskFromSelectRow` and proves the
	// correlated `sub_tasks_count` subquery surfaces all the way up.
	pid := types.NewIDV7Random()
	tid := types.NewIDV7Random()
	now := time.Now().UTC()

	i, m := getInstance(t)
	m.read.ExpectQuery("-- name: SelectTaskByID").
		WithArgs(tid).
		WillReturnRows(m.read.NewRows(taskSelectRowColumns).
			AddRow(tid, pid, types.NullIDV7{}, "Parent",
				types.NullIDV7{}, types.NullIDV7{},
				pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
				types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(3), int64(0), int64(0)),
		)

	out, err := i.GetTask(t.Context(), tid)
	require.NoError(t, err)
	assert.Equal(t, tid, out.ID)
	assert.Equal(t, int64(3), out.SubTasksCount)
}

func Test_Instance_BulkUpdateTasks(t *testing.T) {
	pid := types.NewIDV7Random()
	now := time.Now().UTC()

	// expectBulkUpdate stages the SQL UPDATE call with the given
	// narg values and returns rows for `returned` ids. The args
	// order matches sqlc-generated UpdateTasksBatchParams (declared
	// order: Project, Assignee, DueDate, Completed, Archived, Ids).
	expectBulkUpdate := func(t *testing.T, m mocks,
		assignee types.NullIDV7,
		due pgtype.Timestamptz,
		completed pgtype.Bool,
		archived pgtype.Bool,
		ids []types.IDV7,
		returned []types.IDV7,
	) {
		t.Helper()
		rows := m.write.NewRows(taskRowColumns)
		for _, id := range returned {
			rows.AddRow(
				id,
				pid,
				types.NullIDV7{},
				"T",
				types.NullIDV7{},
				types.NullIDV7{},
				pgtype.Timestamptz{},
				pgtype.Timestamptz{},
				pgtype.Timestamptz{},
				types.NullIDV7{},
				now,
				now,
				types.NullIDV7{},
				int32(0),
				types.NullIDV7{},
				taskWorkspace,
				int64(1),
				pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false)
		}
		m.write.ExpectQuery("-- name: UpdateTasksBatch").
			WithArgs(pid, false, assignee, false, due, false, types.NullIDV7{}, false, pgtype.Int4{}, completed, archived, types.NullIDV7{}, pgtype.Text{}, ids).
			WillReturnRows(rows)
	}

	t.Run("empty TaskIDs short-circuits to empty result with no DB hit", func(t *testing.T) {
		// Guard against an accidental empty-batch query. No write
		// expectation: the test fails if the domain hits the DB.
		i, _ := getInstance(t)
		out, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project: pid,
			TaskIDs: nil,
		})
		require.NoError(t, err)
		assert.Empty(t, out)
	})

	t.Run("no mutable field returns ErrNoTaskUpdates", func(t *testing.T) {
		// Refuses to bump `updated_at` for a no-op payload — keeps
		// the audit trail clean.
		i, _ := getInstance(t)
		_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project: pid,
			TaskIDs: []types.IDV7{types.NewIDV7Random()},
		})
		require.ErrorIs(t, err, projects.ErrNoTaskUpdates)
	})

	t.Run("happy path emits one TaskUpdated + activity per row and busts project cache", func(t *testing.T) {
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		t1, t2 := types.NewIDV7Random(), types.NewIDV7Random()
		assignee := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectAssignees(m, assignee, t1, t2)
		expectBulkUpdate(t, m,
			types.NewNullIDV7FromIDV7(&assignee),
			pgtype.Timestamptz{}, pgtype.Bool{}, pgtype.Bool{},
			[]types.IDV7{t1, t2},
			[]types.IDV7{t1, t2},
		)
		// One broker + activity per row, per tracked field — here only
		// Assignee is set so each task gets a single activity with
		// `details="assignee"`. Combined edits emit multiple rows; see
		// the assignee+due_date subtest below.
		for _, id := range []types.IDV7{t1, t2} {
			m.broker.On("Publish",
				mock.Anything, broker.ChannelNormal,
				mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == id }),
				mock.Anything,
			).Return(types.NewIDV7Random(), nil).Once()
			expectActivityTask(t, m, id, pid, actor,
				repository.ProjectActivitySubjectTask,
				repository.ProjectActivityActionUpdate,
				"assignee")
		}
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project:  pid,
			TaskIDs:  []types.IDV7{t1, t2},
			Assignee: types.Patch[types.IDV7]{Set: true, Value: &assignee},
			Actor:    &actor,
		})
		require.NoError(t, err)
		require.Len(t, out, 2)
	})

	t.Run("null assignee and due date clear them on every task", func(t *testing.T) {
		// A clear-only payload counts as a change: no ErrNoTaskUpdates.
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		t1 := types.NewIDV7Random()

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: UpdateTasksBatch").
			WithArgs(pid, true, types.NullIDV7{}, true, pgtype.Timestamptz{}, false, types.NullIDV7{}, false, pgtype.Int4{},
				pgtype.Bool{}, pgtype.Bool{}, types.NullIDV7{}, pgtype.Text{}, []types.IDV7{t1}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(t1, pid, types.NullIDV7{}, "T",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == t1 }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectActivityTask(t, m, t1, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate, "due_date")
		expectActivityTask(t, m, t1, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate, "assignee")
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project:  pid,
			TaskIDs:  []types.IDV7{t1},
			Assignee: types.Patch[types.IDV7]{Set: true},
			DueDate:  types.Patch[time.Time]{Set: true},
			Actor:    &actor,
		})
		require.NoError(t, err)
		require.Len(t, out, 1)
		assert.False(t, out[0].Assignee.Valid)
		assert.Nil(t, out[0].DueDate)
	})

	t.Run("missing ids return TasksNotFoundError and roll back", func(t *testing.T) {
		// SQL returns one row, two were requested → mismatch → typed
		// error carrying the missing id, transaction rolled back so
		// the one row that did match is also un-updated.
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		t1, t2 := types.NewIDV7Random(), types.NewIDV7Random()
		assignee := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectAssignees(m, assignee, t1, t2)
		expectBulkUpdate(t, m,
			types.NewNullIDV7FromIDV7(&assignee),
			pgtype.Timestamptz{}, pgtype.Bool{}, pgtype.Bool{},
			[]types.IDV7{t1, t2},
			[]types.IDV7{t1}, // t2 silently dropped by the WHERE project=$1 filter
		)
		m.write.ExpectRollback()

		_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project:  pid,
			TaskIDs:  []types.IDV7{t1, t2},
			Assignee: types.Patch[types.IDV7]{Set: true, Value: &assignee},
			Actor:    &actor,
		})
		var notFound projects.TasksNotFoundError
		require.ErrorAs(t, err, &notFound)
		assert.Equal(t, []types.IDV7{t2}, notFound.Missing)
	})

	t.Run("Completed/Archived tri-states forwarded as narg booleans", func(t *testing.T) {
		// Proves the *bool fields reach SQL: *true → BOOL TRUE
		// (NOW() stamp), *false → BOOL FALSE (clear).
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		t1 := types.NewIDV7Random()
		yes := true
		no := false

		m.write.ExpectBegin()
		expectArchivedWith(m, t1)
		expectBulkUpdate(t, m,
			types.NullIDV7{}, pgtype.Timestamptz{},
			db.FromBool(true),  // completed = TRUE
			db.FromBool(false), // archived = FALSE (un-archive)
			[]types.IDV7{t1},
			[]types.IDV7{t1},
		)
		m.broker.On("Publish",
			mock.Anything, broker.ChannelNormal,
			mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == t1 }),
			mock.Anything,
		).Return(types.NewIDV7Random(), nil).Once()
		expectActivityTask(t, m, t1, pid, actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionUpdate)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project:   pid,
			TaskIDs:   []types.IDV7{t1},
			Completed: &yes,
			Archived:  &no,
			Actor:     &actor,
		})
		require.NoError(t, err)
	})

	t.Run("Assignee + DueDate emits two activities per task (due_date then assignee)", func(t *testing.T) {
		// Two tracked fields in the bulk payload ⇒ two activity rows
		// per touched task, with `details` set per field. Order matches
		// `bulkUpdateDetails` (due_date → assignee).
		i, m := getInstance(t)
		actor := types.NewIDV7Random()
		t1, t2 := types.NewIDV7Random(), types.NewIDV7Random()
		assignee := types.NewIDV7Random()
		due := now.Add(72 * time.Hour)

		m.write.ExpectBegin()
		expectAssignees(m, assignee, t1, t2)
		expectBulkUpdate(t, m,
			types.NewNullIDV7FromIDV7(&assignee),
			db.FromTime(due),
			pgtype.Bool{}, pgtype.Bool{},
			[]types.IDV7{t1, t2},
			[]types.IDV7{t1, t2},
		)
		for _, id := range []types.IDV7{t1, t2} {
			m.broker.On("Publish",
				mock.Anything, broker.ChannelNormal,
				mock.MatchedBy(func(msg *messages.TaskUpdated) bool { return msg.TaskID == id }),
				mock.Anything,
			).Return(types.NewIDV7Random(), nil).Once()
			expectActivityTask(t, m, id, pid, actor,
				repository.ProjectActivitySubjectTask,
				repository.ProjectActivityActionUpdate, "due_date")
			expectActivityTask(t, m, id, pid, actor,
				repository.ProjectActivitySubjectTask,
				repository.ProjectActivityActionUpdate, "assignee")
		}
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project:  pid,
			TaskIDs:  []types.IDV7{t1, t2},
			Assignee: types.Patch[types.IDV7]{Set: true, Value: &assignee},
			DueDate:  types.Patch[time.Time]{Set: true, Value: &due},
			Actor:    &actor,
		})
		require.NoError(t, err)
	})
}

func Test_Instance_ListTasks(t *testing.T) {
	pid := types.NewIDV7Random()
	now := time.Now().UTC()

	// Positional indexes into the SelectTasksParams argument vector
	// (see defaultListArgs). Subtests override only the slot they
	// exercise; pgxmock matches the whole vector so the param mapping
	// stays pinned.
	const (
		argArchived      = 4
		argArchivedOnly  = 5
		argWithSubTasks  = 6
		argParentTask    = 10
		argOrder         = 7
		argDesc          = 8
		argName          = 13
		argNumber        = 14
		argAssignee      = 15
		argAssigned      = 16
		argStatus        = 17
		argWithStatus    = 18
		argWithDue       = 19
		argDueAfter      = 20
		argDueBefore     = 21
		argCompleted     = 22
		argCompletedOnly = 23
		argExcludeClosed = 24
		argMilestone     = 25
		argWithMilestone = 26
		argSprint        = 27
		argWithSprint    = 28
		argLabelValues   = 29
		argLabelCats     = 30
		argLabels        = 31
	)

	// defaultListArgs is the full SelectTasksParams argument vector with
	// every filter at its "unset" value, in the exact order sqlc emits
	// them. Adding a column to the query means updating this one builder
	// (and the index block above) rather than every subtest.
	defaultListArgs := func() []any {
		return []any{
			pid,                  // project
			int32(20),            // limit
			int32(0),             // offset
			pgtype.Bool{},        // nested
			pgtype.Bool{},        // archived
			pgtype.Bool{},        // archived_only
			pgtype.Bool{},        // with_sub_tasks
			pgtype.Text{},        // order
			pgtype.Bool{},        // desc
			pgtype.Bool{},        // inherit_planning
			types.NullIDV7{},     // parent_task
			pgtype.Bool{},        // top_level_only
			[]types.IDV7(nil),    // parents
			pgtype.Text{},        // name
			pgtype.Int8{},        // number
			[]types.IDV7(nil),    // assignee
			pgtype.Bool{},        // assigned
			[]types.IDV7(nil),    // status
			pgtype.Bool{},        // with_status
			pgtype.Bool{},        // with_due
			pgtype.Timestamptz{}, // due_after
			pgtype.Timestamptz{}, // due_before
			pgtype.Bool{},        // completed
			pgtype.Bool{},        // completed_only
			pgtype.Bool{},        // exclude_closed
			[]types.IDV7(nil),    // milestone
			pgtype.Bool{},        // with_milestone
			[]int32(nil),         // sprint
			pgtype.Bool{},        // with_sprint
			[]types.IDV7(nil),    // label_values
			[]types.IDV7(nil),    // label_categories
			[]byte(nil),          // labels
		}
	}

	// expectListTasksQuery returns one row stub; the test asserts the
	// param mapping by way of pgxmock's WithArgs matching.
	expectListTasksQuery := func(m mocks, args ...any) {
		t.Helper()
		m.read.ExpectQuery("-- name: SelectTasks").
			WithArgs(args...).
			WillReturnRows(m.read.NewRows(taskListColumns).
				AddRow(types.NewIDV7Random(), pid, types.NullIDV7{}, "A",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(0), int64(0), int64(0), int64(1), true),
			)
	}

	t.Run("no order ⇒ default (Order/Desc unset)", func(t *testing.T) {
		i, m := getInstance(t)

		// All filters omitted — pgxmock pins the param mapping.
		expectListTasksQuery(m, defaultListArgs()...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
		})
		require.NoError(t, err)
	})

	t.Run("OrderTasksCreated explicit ⇒ Order stays unset (default branch)", func(t *testing.T) {
		// The domain treats the default value as "no override" so it
		// doesn't bother the SQL with an extra `@order` value the
		// default branch would handle anyway.
		i, m := getInstance(t)

		expectListTasksQuery(m, defaultListArgs()...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			Order: projects.OrderTasksCreated,
		})
		require.NoError(t, err)
	})

	t.Run("Name filter is forwarded as @name (SQL applies ILIKE %...%)", func(t *testing.T) {
		// The needle reaches SQL verbatim; the wrapping ILIKE wildcards
		// live in the query. Whitespace is trimmed by the input parser,
		// not by the domain, so the domain accepts the string as-is.
		i, m := getInstance(t)
		needle := "PaY"

		args := defaultListArgs()
		args[argName] = db.FromString(needle)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			Name: &needle,
		})
		require.NoError(t, err)
	})

	t.Run("SubTasksCount is propagated from the SQL row to Task", func(t *testing.T) {
		// The list query embeds `sub_tasks_count` as a correlated
		// subquery; the domain reads it directly. Inject a non-zero
		// value to prove the wiring isn't silently dropping it.
		i, m := getInstance(t)
		tid := types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectTasks").
			WithArgs(defaultListArgs()...).
			WillReturnRows(m.read.NewRows(taskListColumns).
				AddRow(tid, pid, types.NullIDV7{}, "Parent",
					types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false, int64(7), int64(0), int64(0), int64(1), true),
			)

		out, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
		})
		require.NoError(t, err)
		require.Len(t, out, 1)
		assert.Equal(t, int64(7), out[0].SubTasksCount)
	})

	t.Run("Archived/Completed flags forwarded only when true", func(t *testing.T) {
		// Default false ⇒ the SQL @archived/@completed nargs stay
		// NULL (the COALESCE-to-FALSE branch hides those rows).
		// Setting either to true emits the param so the SQL CASE
		// keeps the row.
		i, m := getInstance(t)

		args := defaultListArgs()
		args[argArchived] = db.FromBool(true)
		args[argCompleted] = db.FromBool(true)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			Archived: true, Completed: true,
		})
		require.NoError(t, err)
	})

	t.Run("the label filter is sent as JSON", func(t *testing.T) {
		i, m := getInstance(t)
		category := types.NewIDV7Random()
		filter := &labels.Filter{Op: labels.OpTerm, Category: category, Kind: labels.KindSet}
		raw, err := json.Marshal(filter)
		require.NoError(t, err)

		args := defaultListArgs()
		args[argLabels] = raw
		args[argLabelValues] = []types.IDV7{}
		args[argLabelCats] = []types.IDV7{category}
		expectListTasksQuery(m, args...)

		_, _, err = i.ListTasks(t.Context(), projects.ListTasksParams{Project: pid, Limit: 20, Labels: filter})
		require.NoError(t, err)
	})

	t.Run("default leaves completed and completed_only unset (open tasks only)", func(t *testing.T) {
		i, m := getInstance(t)
		expectListTasksQuery(m, defaultListArgs()...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{Project: pid, Limit: 20})
		require.NoError(t, err)
	})

	t.Run("a numeric search also matches the task number", func(t *testing.T) {
		for _, search := range []string{"123", "#123", " #123 "} {
			i, m := getInstance(t)
			args := defaultListArgs()
			args[argName] = db.FromString(search)
			args[argNumber] = db.FromInt8(123)
			expectListTasksQuery(m, args...)

			_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{Project: pid, Limit: 20, Name: &search})
			require.NoError(t, err, search)
		}
	})

	t.Run("a text search leaves the number unset", func(t *testing.T) {
		i, m := getInstance(t)
		search := "12 apples"
		args := defaultListArgs()
		args[argName] = db.FromString(search)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{Project: pid, Limit: 20, Name: &search})
		require.NoError(t, err)
	})

	t.Run("Milestone and WithMilestone are forwarded", func(t *testing.T) {
		i, m := getInstance(t)
		m1 := types.NewIDV7Random()
		args := defaultListArgs()
		args[argMilestone] = []types.IDV7{m1}
		args[argWithMilestone] = db.FromBool(true)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20, Milestone: []types.IDV7{m1}, WithMilestone: new(true),
		})
		require.NoError(t, err)
	})

	t.Run("CompletedOnly alone is forwarded as @completed_only", func(t *testing.T) {
		i, m := getInstance(t)
		args := defaultListArgs()
		args[argCompletedOnly] = db.FromBool(true)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{Project: pid, Limit: 20, CompletedOnly: true})
		require.NoError(t, err)
	})

	t.Run("ArchivedOnly and WithSubTasks are forwarded", func(t *testing.T) {
		i, m := getInstance(t)
		args := defaultListArgs()
		args[argArchivedOnly] = db.FromBool(true)
		args[argWithSubTasks] = db.FromBool(false)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20, ArchivedOnly: true, WithSubTasks: new(false),
		})
		require.NoError(t, err)
	})

	t.Run("WithSubTasks is ignored with ParentTask", func(t *testing.T) {
		i, m := getInstance(t)
		parent := types.NewIDV7Random()
		args := defaultListArgs()
		args[argParentTask] = types.NewNullIDV7FromIDV7(&parent)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20, ParentTask: &parent, WithSubTasks: new(true),
		})
		require.NoError(t, err)
	})

	t.Run("CompletedOnly composes with top_level_only, assignee and archived", func(t *testing.T) {
		i, m := getInstance(t)
		u1 := types.NewIDV7Random()
		args := defaultListArgs()
		args[11] = db.FromBool(true) // top_level_only
		args[argAssignee] = []types.IDV7{u1}
		args[argArchived] = db.FromBool(true)
		args[argCompletedOnly] = db.FromBool(true)
		args[argOrder] = db.FromString("done_at")
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			TopLevelOnly: true, Assignee: []types.IDV7{u1}, Archived: true,
			CompletedOnly: true, Order: projects.OrderTasksDoneAt,
		})
		require.NoError(t, err)
	})

	t.Run("Assignee/Status slices forwarded verbatim", func(t *testing.T) {
		// Plain set-membership filter: no NULL handling in the slice
		// itself any more — that's what the tri-state Assigned /
		// WithStatus filters are for. The domain just passes the
		// slice through to SQL.
		i, m := getInstance(t)
		u1 := types.NewIDV7Random()
		s1 := types.NewIDV7Random()
		assignees := []types.IDV7{u1}
		statuses := []types.IDV7{s1}

		args := defaultListArgs()
		args[argAssignee] = assignees
		args[argStatus] = statuses
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			Assignee: assignees,
			Status:   statuses,
		})
		require.NoError(t, err)
	})

	t.Run("Assigned tri-state forwarded only when set", func(t *testing.T) {
		// *true → @assigned BOOL TRUE; the SQL then restricts to
		// `assignee IS NOT NULL`. nil keeps the narg unset.
		i, m := getInstance(t)
		yes := true

		args := defaultListArgs()
		args[argAssigned] = db.FromBool(true)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			Assigned: &yes,
		})
		require.NoError(t, err)
	})

	t.Run("WithStatus tri-state forwarded only when set", func(t *testing.T) {
		// *false → @with_status BOOL FALSE; SQL restricts to
		// `status IS NULL` (tasks in the implicit "todo" bucket).
		i, m := getInstance(t)
		no := false

		args := defaultListArgs()
		args[argWithStatus] = db.FromBool(false)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			WithStatus: &no,
		})
		require.NoError(t, err)
	})

	t.Run("WithDue tri-state forwarded only when set", func(t *testing.T) {
		// *true → @with_due BOOL TRUE; SQL restricts to `due_date IS
		// NOT NULL`. *false → BOOL FALSE (`due_date IS NULL`). nil
		// keeps the narg unset.
		cases := []struct {
			name string
			val  bool
		}{
			{"with a due date", true},
			{"without a due date", false},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				i, m := getInstance(t)
				v := c.val

				args := defaultListArgs()
				args[argWithDue] = db.FromBool(c.val)
				expectListTasksQuery(m, args...)

				_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
					Project: pid, Limit: 20,
					WithDue: &v,
				})
				require.NoError(t, err)
			})
		}
	})

	t.Run("DueAfter/DueBefore bounds forwarded only when set", func(t *testing.T) {
		// Each bound reaches SQL as a TIMESTAMPTZ narg; nil leaves the
		// slot unset. They compose into an inclusive window.
		i, m := getInstance(t)
		after := now.Add(-24 * time.Hour)
		before := now.Add(24 * time.Hour)

		args := defaultListArgs()
		args[argDueAfter] = db.FromTime(after)
		args[argDueBefore] = db.FromTime(before)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			DueAfter: &after, DueBefore: &before,
		})
		require.NoError(t, err)
	})

	t.Run("OrderDesc=true on default order sets the @desc flag", func(t *testing.T) {
		i, m := getInstance(t)

		args := defaultListArgs()
		args[argDesc] = db.FromBool(true)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			OrderDesc: true,
		})
		require.NoError(t, err)
	})

	t.Run("named orders pass @order through verbatim", func(t *testing.T) {
		// One coverage row per non-default order — proves each enum
		// value reaches SQL as the expected string. Direction is
		// covered separately above and below.
		cases := []struct {
			name  string
			order projects.ListTasksOrder
		}{
			{"name", projects.OrderTasksName},
			{"assignee", projects.OrderTasksAssignee},
			{"due_date", projects.OrderTasksDueDate},
			{"done_at", projects.OrderTasksDoneAt},
			{"position", projects.OrderTasksPosition},
		}
		for _, c := range cases {
			t.Run(c.name, func(t *testing.T) {
				i, m := getInstance(t)

				args := defaultListArgs()
				args[argOrder] = db.FromString(c.name)
				expectListTasksQuery(m, args...)

				_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
					Project: pid, Limit: 20,
					Order: c.order,
				})
				require.NoError(t, err)
			})
		}
	})

	t.Run("named order + OrderDesc=true sets both @order and @desc", func(t *testing.T) {
		i, m := getInstance(t)

		args := defaultListArgs()
		args[argOrder] = db.FromString("name")
		args[argDesc] = db.FromBool(true)
		expectListTasksQuery(m, args...)

		_, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20,
			Order: projects.OrderTasksName, OrderDesc: true,
		})
		require.NoError(t, err)
	})
}
