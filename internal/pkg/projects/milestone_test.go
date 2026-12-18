package projects_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

var milestoneRowColumns = []string{
	"id", "project", "name", "due_date", "description_document", "completed_at", "created_at", "updated_at",
}

// milestoneCountColumns extends milestoneRowColumns with the linked
// tasks count returned by the read queries.
var milestoneCountColumns = append(append([]string{}, milestoneRowColumns...), "tasks_count")

// expectProjectMilestones stages a cached project lookup (cache hit, no
// query) reporting whether the project has milestones enabled.
func expectProjectMilestones(m mocks, pid types.IDV7, enabled bool) {
	m.store.On("Once", mock.Anything, fmt.Sprintf("project:id:%s", pid.String()),
		mock.Anything, mock.AnythingOfType("time.Duration"), mock.Anything).
		Run(func(args mock.Arguments) {
			dest, _ := args.Get(2).(**repository.SelectProjectByIDRow)
			*dest = &repository.SelectProjectByIDRow{Project: repository.Project{
				ID: pid, Name: "P", Slug: "p", MilestonesEnabled: enabled,
			}}
		}).
		Return(nil).Once()
}

// milestoneRow builds a projects_milestones row for `id` in `pid`.
func milestoneRow(m mocks, id, pid types.IDV7, name string) *pgxmock.Rows {
	now := time.Now().UTC()
	return m.write.NewRows(milestoneRowColumns).
		AddRow(id, pid, name, pgtype.Timestamptz{}, types.NullIDV7{}, pgtype.Timestamptz{}, now, now)
}

// expectMilestoneReload stages the in-transaction reload of a written
// milestone with its linked tasks count.
func expectMilestoneReload(m mocks, id, pid types.IDV7, name string, completedAt pgtype.Timestamptz, tasksCount int64) {
	now := time.Now().UTC()
	m.write.ExpectQuery("-- name: SelectProjectMilestoneWithTasksCount").
		WithArgs(id).
		WillReturnRows(m.write.NewRows(milestoneCountColumns).
			AddRow(id, pid, name, pgtype.Timestamptz{}, types.NullIDV7{}, completedAt, now, now, tasksCount))
}

// expectMilestoneActivity stages the activity recorded on a milestone.
func expectMilestoneActivity(
	t testing.TB,
	m mocks,
	mid, pid, actor types.IDV7,
	action repository.ProjectActivityAction,
) {
	t.Helper()
	expectActivityTask(t, m, mid, pid, actor, repository.ProjectActivitySubjectMilestone, action)
}

func Test_Instance_CreateMilestone(t *testing.T) {
	pid, actor := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("inserts the milestone and records a create activity", func(t *testing.T) {
		i, m := getInstance(t)
		mid := types.NewIDV7Random()
		due := time.Now().UTC().Add(72 * time.Hour)

		expectProjectMilestones(m, pid, true)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertProjectMilestone").
			WithArgs(pid, "v1", db.FromTime(due), types.NullIDV7{}).
			WillReturnRows(milestoneRow(m, mid, pid, "v1"))
		expectMilestoneActivity(t, m, mid, pid, actor, repository.ProjectActivityActionCreate)
		m.write.ExpectCommit()

		out, err := i.CreateMilestone(t.Context(), projects.CreateMilestoneParams{
			Project: pid, Name: "v1", DueDate: &due, Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, mid, out.ID)
	})

	t.Run("disabled milestones are refused", func(t *testing.T) {
		i, m := getInstance(t)
		expectProjectMilestones(m, pid, false)

		_, err := i.CreateMilestone(t.Context(), projects.CreateMilestoneParams{Project: pid, Name: "v1"})
		require.ErrorIs(t, err, projects.ErrMilestonesDisabled)
	})

	t.Run("invalid name is refused without touching the database", func(t *testing.T) {
		i, _ := getInstance(t)
		for _, name := range []string{"", strings.Repeat("a", projects.MaxMilestoneNameLength+1)} {
			_, err := i.CreateMilestone(t.Context(), projects.CreateMilestoneParams{Project: pid, Name: name})
			require.ErrorIs(t, err, projects.ErrInvalidMilestoneName)
		}
	})

	t.Run("a used name is ErrUsedMilestoneName", func(t *testing.T) {
		i, m := getInstance(t)
		expectProjectMilestones(m, pid, true)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertProjectMilestone").
			WithArgs(pid, "v1", pgtype.Timestamptz{}, types.NullIDV7{}).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		_, err := i.CreateMilestone(t.Context(), projects.CreateMilestoneParams{Project: pid, Name: "v1"})
		require.ErrorIs(t, err, projects.ErrUsedMilestoneName)
	})
}

func Test_Instance_UpdateMilestone(t *testing.T) {
	pid, mid, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("renames and removes the due date", func(t *testing.T) {
		i, m := getInstance(t)
		name := "v2"

		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectMilestoneByID").
			WithArgs(mid).
			WillReturnRows(milestoneRow(m, mid, pid, "v1"))
		expectProjectMilestones(m, pid, true)
		m.write.ExpectQuery("-- name: UpdateProjectMilestone").
			WithArgs(db.FromString(name), true, pgtype.Timestamptz{}, types.NullIDV7{}, mid).
			WillReturnRows(milestoneRow(m, mid, pid, name))
		expectMilestoneActivity(t, m, mid, pid, actor, repository.ProjectActivityActionUpdate)
		expectMilestoneReload(m, mid, pid, name, pgtype.Timestamptz{}, 3)
		m.write.ExpectCommit()

		out, err := i.UpdateMilestone(t.Context(), mid, projects.UpdateMilestoneParams{
			Name: &name, DueDate: types.Patch[time.Time]{Set: true}, Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, name, out.Name)
		assert.Equal(t, int64(3), out.TasksCount)
	})

	t.Run("disabled milestones are refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectMilestoneByID").
			WithArgs(mid).
			WillReturnRows(milestoneRow(m, mid, pid, "v1"))
		expectProjectMilestones(m, pid, false)
		m.write.ExpectRollback()

		_, err := i.UpdateMilestone(t.Context(), mid, projects.UpdateMilestoneParams{})
		require.ErrorIs(t, err, projects.ErrMilestonesDisabled)
	})

	t.Run("unknown milestone", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectProjectMilestoneByID").WithArgs(mid).WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.UpdateMilestone(t.Context(), mid, projects.UpdateMilestoneParams{})
		require.ErrorIs(t, err, projects.ErrNoSuchMilestone)
	})
}

func Test_Instance_SetMilestoneCompleted(t *testing.T) {
	i, m := getInstance(t)
	pid, mid, actor := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()

	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectProjectMilestoneByID").
		WithArgs(mid).
		WillReturnRows(milestoneRow(m, mid, pid, "v1"))
	expectProjectMilestones(m, pid, true)
	m.write.ExpectQuery("-- name: SetProjectMilestoneCompleted").
		WithArgs(true, mid).
		WillReturnRows(m.write.NewRows(milestoneRowColumns).
			AddRow(mid, pid, "v1", pgtype.Timestamptz{}, types.NullIDV7{}, db.FromTime(now), now, now))
	expectMilestoneActivity(t, m, mid, pid, actor, repository.ProjectActivityActionComplete)
	expectMilestoneReload(m, mid, pid, "v1", db.FromTime(now), 3)
	m.write.ExpectCommit()

	out, err := i.SetMilestoneCompleted(t.Context(), mid, true, &actor)
	require.NoError(t, err)
	assert.NotNil(t, out.CompletedAt)
	assert.Equal(t, int64(3), out.TasksCount)
}

func Test_Instance_DeleteMilestone(t *testing.T) {
	i, m := getInstance(t)
	pid, mid, actor, doc := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()
	row := func() *pgxmock.Rows {
		return m.write.NewRows(milestoneRowColumns).
			AddRow(mid, pid, "v1", pgtype.Timestamptz{}, types.NewNullIDV7FromIDV7(&doc), pgtype.Timestamptz{}, now, now)
	}

	m.write.ExpectBegin()
	m.write.ExpectQuery("-- name: SelectProjectMilestoneByID").WithArgs(mid).WillReturnRows(row())
	expectProjectMilestones(m, pid, true)
	// Tasks are unlinked by the FK; boards and the description go here.
	m.write.ExpectQuery("-- name: DeleteProjectMilestone").WithArgs(mid).WillReturnRows(row())
	m.write.ExpectExec("-- name: RemoveMilestoneFromProjectBoards").
		WithArgs(mid, pid).
		WillReturnResult(pgxmock.NewResult("UPDATE", 1))
	m.write.ExpectExec("-- name: DeleteMilestoneDescriptionDocument").
		WithArgs(doc).
		WillReturnResult(pgxmock.NewResult("DELETE", 1))
	expectMilestoneActivity(t, m, mid, pid, actor, repository.ProjectActivityActionDelete)
	m.write.ExpectCommit()

	require.NoError(t, i.DeleteMilestone(t.Context(), mid, &actor))
}

func Test_Instance_ListMilestones(t *testing.T) {
	i, m := getInstance(t)
	pid := types.NewIDV7Random()
	now := time.Now().UTC()

	m.read.ExpectQuery("-- name: SelectProjectMilestones").
		WithArgs(pid).
		WillReturnRows(m.read.NewRows(milestoneCountColumns).
			AddRow(types.NewIDV7Random(), pid, "v1", pgtype.Timestamptz{}, types.NullIDV7{}, pgtype.Timestamptz{}, now, now, int64(4)).
			AddRow(types.NewIDV7Random(), pid, "v2", pgtype.Timestamptz{}, types.NullIDV7{}, pgtype.Timestamptz{}, now, now, int64(0)),
		)

	out, err := i.ListMilestones(t.Context(), pid)
	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.Equal(t, "v2", out[1].Name)
	assert.Equal(t, int64(4), out[0].TasksCount)
}

func Test_Instance_GetMilestone(t *testing.T) {
	pid, mid := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("returns the milestone with its tasks count", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectProjectMilestoneWithTasksCount").
			WithArgs(mid).
			WillReturnRows(m.read.NewRows(milestoneCountColumns).
				AddRow(mid, pid, "v1", pgtype.Timestamptz{}, types.NullIDV7{}, pgtype.Timestamptz{}, now, now, int64(7)),
			)

		out, err := i.GetMilestone(t.Context(), mid)
		require.NoError(t, err)
		assert.Equal(t, pid, out.Project)
		assert.Equal(t, int64(7), out.TasksCount)
	})

	t.Run("unknown milestone", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectProjectMilestoneWithTasksCount").WithArgs(mid).WillReturnError(pgx.ErrNoRows)

		_, err := i.GetMilestone(t.Context(), mid)
		require.ErrorIs(t, err, projects.ErrNoSuchMilestone)
	})
}

func Test_Instance_TaskMilestone(t *testing.T) {
	pid, actor := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("a top-level task is created with a milestone of its project", func(t *testing.T) {
		i, m := getInstance(t)
		mid, tid := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectProjectMilestones(m, pid, true)
		m.write.ExpectQuery("-- name: SelectProjectMilestoneByID").
			WithArgs(mid).
			WillReturnRows(milestoneRow(m, mid, pid, "v1"))
		expectClaimTaskNumber(m, pid)
		expectLockProject(m, pid)
		expectShift(m, pid, 1, 0, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{})
		m.write.ExpectQuery("-- name: InsertTask").
			WithArgs(pid, "T", types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{}, types.NullIDV7{},
				pgtype.Timestamptz{}, types.NewNullIDV7FromIDV7(&actor), types.NewNullIDV7FromIDV7(&mid), pgtype.Int4{}, taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T", types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NewNullIDV7FromIDV7(&actor),
					now, now, types.NullIDV7{}, int32(0), types.NewNullIDV7FromIDV7(&mid), taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		expectBrokerTaskCreated(t, m, tid, pid)
		expectActivityTask(
			t,
			m,
			tid,
			pid,
			actor,
			repository.ProjectActivitySubjectTask,
			repository.ProjectActivityActionCreate,
		)
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project: pid, Name: "T", Milestone: &mid, Actor: &actor,
		})
		require.NoError(t, err)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&mid), out.Milestone)
	})

	t.Run("a sub-task cannot have a milestone", func(t *testing.T) {
		i, m := getInstance(t)
		parent, mid := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectSelectTask(m, taskFixture{id: parent, project: pid})
		m.write.ExpectRollback()

		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project: pid, Name: "S", ParentTask: &parent, Milestone: &mid,
		})
		require.ErrorIs(t, err, projects.ErrMilestoneOnSubTask)
	})

	t.Run("a milestone of another project is not found", func(t *testing.T) {
		i, m := getInstance(t)
		mid := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectProjectMilestones(m, pid, true)
		m.write.ExpectQuery("-- name: SelectProjectMilestoneByID").
			WithArgs(mid).WillReturnRows(milestoneRow(m, mid, types.NewIDV7Random(), "elsewhere"))
		m.write.ExpectRollback()

		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{Project: pid, Name: "T", Milestone: &mid})
		require.ErrorIs(t, err, projects.ErrNoSuchMilestone)
	})

	t.Run("updating the milestone records a milestone activity", func(t *testing.T) {
		i, m := getInstance(t)
		tid, mid := types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectSelectTask(m, taskFixture{id: tid, project: pid})
		expectProjectMilestones(m, pid, true)
		m.write.ExpectQuery("-- name: SelectProjectMilestoneByID").
			WithArgs(mid).
			WillReturnRows(milestoneRow(m, mid, pid, "v1"))
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
				false, types.NullIDV7{}, false, types.NullIDV7{}, false, pgtype.Timestamptz{},
				false, types.NewNullIDV7FromIDV7(&mid), false, pgtype.Int4{}, pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T", types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NewNullIDV7FromIDV7(&mid), taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		expectMovedEvents(
			t,
			m,
			taskFixture{id: tid, project: pid},
			actor,
			repository.ProjectActivitySubjectTask,
			"milestone",
		)
		m.write.ExpectCommit()

		_, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Milestone: types.Patch[types.IDV7]{Set: true, Value: &mid}, Actor: &actor,
		})
		require.NoError(t, err)
	})

	t.Run("clearing the milestone while milestones are disabled is refused", func(t *testing.T) {
		i, m := getInstance(t)
		tid := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectSelectTask(m, taskFixture{id: tid, project: pid})
		expectProjectMilestones(m, pid, false)
		m.write.ExpectRollback()

		_, err := i.UpdateTask(
			t.Context(),
			tid,
			projects.UpdateTaskParams{Milestone: types.Patch[types.IDV7]{Set: true}},
		)
		require.ErrorIs(t, err, projects.ErrMilestonesDisabled)
	})

	t.Run("a batch holding a sub-task is refused and rolled back", func(t *testing.T) {
		i, m := getInstance(t)
		mid, top, sub, parent := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

		m.write.ExpectBegin()
		expectProjectMilestones(m, pid, true)
		m.write.ExpectQuery("-- name: SelectProjectMilestoneByID").
			WithArgs(mid).
			WillReturnRows(milestoneRow(m, mid, pid, "v1"))
		m.write.ExpectQuery("-- name: UpdateTasksBatch").
			WithArgs(pid, false, types.NullIDV7{}, false, pgtype.Timestamptz{}, false, types.NewNullIDV7FromIDV7(&mid), false, pgtype.Int4{},
				pgtype.Bool{}, pgtype.Bool{}, types.NullIDV7{}, pgtype.Text{}, []types.IDV7{top, sub}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(top, pid, types.NullIDV7{}, "T", types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NewNullIDV7FromIDV7(&mid), taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false).
				AddRow(sub, pid, types.NewNullIDV7FromIDV7(&parent), "S", types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NewNullIDV7FromIDV7(&mid), taskWorkspace, int64(1), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.write.ExpectRollback()

		_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project: pid, TaskIDs: []types.IDV7{top, sub},
			Milestone: types.Patch[types.IDV7]{Set: true, Value: &mid},
		})
		require.ErrorIs(t, err, projects.ErrMilestoneOnSubTask)
	})
}

func Test_Instance_BoardMilestones(t *testing.T) {
	pid, owner := types.NewIDV7Random(), types.NewIDV7Random()
	m1, m2 := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("milestones of the project are stored", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectProjectMilestones(m, pid, true)
		m.write.ExpectQuery("-- name: CountProjectMilestonesAmong").
			WithArgs(pid, []types.IDV7{m1, m2}).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(2)))
		expectSlugPick(m, pid, "b")
		m.write.ExpectQuery("-- name: InsertProjectBoard").
			WithArgs(pid, owner, "B", false, []types.IDV7{}, []types.IDV7{}, false, false, false, "b", []types.IDV7{m1, m2}, []int32{}, false, []byte(nil)).
			WillReturnRows(boardRow(m, projects.Board{
				ID: types.NewIDV7Random(), Project: pid, Name: "B", Slug: "b",
				Statuses: []types.IDV7{}, Assignees: []types.IDV7{}, Milestones: []types.IDV7{m1, m2},
			}))
		m.write.ExpectCommit()

		out, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{
			Project: pid, Owner: owner, Name: "B", Milestones: []types.IDV7{m1, m2, m1},
		})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{m1, m2}, out.Milestones)
	})

	t.Run("an id that is not a milestone of the project is refused", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectProjectMilestones(m, pid, true)
		m.write.ExpectQuery("-- name: CountProjectMilestonesAmong").
			WithArgs(pid, []types.IDV7{m1}).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectRollback()

		_, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{
			Project: pid, Owner: owner, Name: "B", Milestones: []types.IDV7{m1},
		})
		require.ErrorIs(t, err, projects.ErrInvalidBoardMilestone)
	})

	t.Run("milestones on a board are refused while disabled", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectProjectMilestones(m, pid, false)
		m.write.ExpectRollback()

		_, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{
			Project: pid, Owner: owner, Name: "B", Milestones: []types.IDV7{m1},
		})
		require.ErrorIs(t, err, projects.ErrMilestonesDisabled)
	})
}
