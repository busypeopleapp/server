package projects_test

import (
	"fmt"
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

// sprintBegin is a Monday.
var sprintBegin = time.Date(2026, time.November, 2, 0, 0, 0, 0, time.UTC)

// sprintProjectRow is a project with two-week sprints starting on
// Mondays from sprintBegin, `current` being the current sprint.
func sprintProjectRow(pid types.IDV7, enabled bool, current int32) repository.Project {
	return repository.Project{
		ID: pid, Name: "P", Slug: "p",
		SprintsEnabled:   enabled,
		SprintStartDay:   db.FromInt2(1),
		SprintLengthDays: db.FromInt4(14),
		SprintBeginDate:  db.FromDate(sprintBegin),
		CurrentSprint:    current,
	}
}

// expectProjectSprints stages a cached project lookup (cache hit, no
// query) with the sprint settings of sprintProjectRow.
func expectProjectSprints(m mocks, pid types.IDV7, enabled bool, current int32) {
	m.store.On("Once", mock.Anything, fmt.Sprintf("project:id:%s", pid.String()),
		mock.Anything, mock.AnythingOfType("time.Duration"), mock.Anything).
		Run(func(args mock.Arguments) {
			dest, _ := args.Get(2).(**repository.SelectProjectByIDRow)
			*dest = &repository.SelectProjectByIDRow{Project: sprintProjectRow(pid, enabled, current)}
		}).
		Return(nil).Once()
}

// expectSelectSprintProject stages the SelectProjectByID read of a close.
func expectSelectSprintProject(m mocks, pid types.IDV7, enabled bool, current int32) {
	p := sprintProjectRow(pid, enabled, current)
	m.write.ExpectQuery("-- name: SelectProjectByID").
		WithArgs(pid).
		WillReturnRows(m.write.NewRows(testhelpers.ProjectByIDRowColumns).
			AddRow(p.ID, p.Name, p.Description, p.Workspace, p.CreatedAt, p.UpdatedAt, p.LucideIcon, p.Private,
				p.Slug, p.MilestonesEnabled, p.SprintsEnabled, p.SprintStartDay, p.SprintLengthDays,
				p.SprintBeginDate, p.CurrentSprint, nil, nil, false, int64(0), int64(0), int64(0)))
}

// expectCountSprintTasks stages the task counts of `sprints` on `q`,
// returning one row per entry of `counts` (sprint, tasks, done).
func expectCountSprintTasks(q pgxmock.PgxConnIface, pid types.IDV7, sprints []int32, counts ...[3]int64) {
	rows := q.NewRows([]string{"sprint", "tasks_count", "done_tasks_count"})
	for _, c := range counts {
		rows.AddRow(int32(c[0]), c[1], c[2])
	}
	q.ExpectQuery("-- name: CountSprintTasks").WithArgs(pid, sprints).WillReturnRows(rows)
}

func day(month time.Month, d int) time.Time {
	return time.Date(2026, month, d, 0, 0, 0, 0, time.UTC)
}

func TestSprintSettings_Sprint(t *testing.T) {
	monday, length := time.Monday, int32(14)
	s := projects.SprintSettings{
		Enabled: true, StartDay: &monday, LengthDays: &length, BeginDate: &sprintBegin, Current: 2,
	}

	assert.Equal(t, projects.Sprint{
		Number: 1, StartDate: day(time.November, 2), EndDate: day(time.November, 15), Closed: true,
	}, s.Sprint(1))
	assert.Equal(t, projects.Sprint{
		Number: 2, StartDate: day(time.November, 16), EndDate: day(time.November, 29), Current: true,
	}, s.Sprint(2))
	assert.Equal(t, projects.Sprint{
		Number: 3, StartDate: day(time.November, 30), EndDate: day(time.December, 13),
	}, s.Sprint(3))
}

func TestSprintSettings_Validate(t *testing.T) {
	monday, tuesday := time.Monday, time.Tuesday
	length, zero, tooLong := int32(7), int32(0), int32(projects.MaxSprintLengthDays+1)

	for name, tc := range map[string]struct {
		s     projects.SprintSettings
		valid bool
	}{
		"disabled without settings": {projects.SprintSettings{}, true},
		"complete": {projects.SprintSettings{
			Enabled: true, StartDay: &monday, LengthDays: &length, BeginDate: &sprintBegin,
		}, true},
		"missing begin date": {projects.SprintSettings{
			Enabled: true, StartDay: &monday, LengthDays: &length,
		}, false},
		"zero length": {projects.SprintSettings{
			Enabled: true, StartDay: &monday, LengthDays: &zero, BeginDate: &sprintBegin,
		}, false},
		"too long": {projects.SprintSettings{
			Enabled: true, StartDay: &monday, LengthDays: &tooLong, BeginDate: &sprintBegin,
		}, false},
		"begin date on another day": {projects.SprintSettings{
			Enabled: true, StartDay: &tuesday, LengthDays: &length, BeginDate: &sprintBegin,
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.valid {
				require.NoError(t, tc.s.Validate())
			} else {
				require.ErrorIs(t, tc.s.Validate(), projects.ErrInvalidSprintSettings)
			}
		})
	}
}

func TestSprintSettings_Merge(t *testing.T) {
	monday, length, enabled := time.Monday, int32(7), true
	begin := time.Date(2026, time.November, 2, 15, 30, 0, 0, time.UTC)

	s := projects.SprintSettings{Current: 3}.Merge(projects.SprintSettingsParams{
		Enabled: &enabled, StartDay: &monday, LengthDays: &length, BeginDate: &begin,
	})
	assert.True(t, s.Enabled)
	assert.Equal(t, sprintBegin, *s.BeginDate, "the begin date is truncated to its day")
	assert.Equal(t, int32(3), s.Current)
	require.NoError(t, s.Validate())
}

func Test_Instance_GetSprint(t *testing.T) {
	pid := types.NewIDV7Random()

	t.Run("returns the sprint", func(t *testing.T) {
		i, m := getInstance(t)
		expectProjectSprints(m, pid, true, 2)
		expectCountSprintTasks(m.read, pid, []int32{2}, [3]int64{2, 5, 3})

		out, err := i.GetSprint(t.Context(), pid, 2)
		require.NoError(t, err)
		assert.Equal(t, day(time.November, 16), out.StartDate)
		assert.True(t, out.Current)
		assert.Equal(t, int64(5), out.TasksCount)
		assert.Equal(t, int64(3), out.DoneTasksCount)
	})

	t.Run("disabled sprints", func(t *testing.T) {
		i, m := getInstance(t)
		expectProjectSprints(m, pid, false, 1)

		_, err := i.GetSprint(t.Context(), pid, 1)
		require.ErrorIs(t, err, projects.ErrSprintsDisabled)
	})

	t.Run("number below 1", func(t *testing.T) {
		i, m := getInstance(t)
		expectProjectSprints(m, pid, true, 1)

		_, err := i.GetSprint(t.Context(), pid, 0)
		require.ErrorIs(t, err, projects.ErrInvalidSprint)
	})
}

func Test_Instance_ListSprints(t *testing.T) {
	pid := types.NewIDV7Random()

	t.Run("pages past, current and upcoming sprints with their counts", func(t *testing.T) {
		i, m := getInstance(t)
		expectProjectSprints(m, pid, true, 2)
		// Sprints 1..2 plus 3 upcoming = 5; the page is sprints 2 to 4.
		expectCountSprintTasks(m.read, pid, []int32{2, 3, 4}, [3]int64{2, 6, 1}, [3]int64{4, 1, 0})

		out, total, err := i.ListSprints(t.Context(), pid, projects.ListSprintsParams{Upcoming: 3, Limit: 3, Offset: 1})
		require.NoError(t, err)
		assert.Equal(t, int64(5), total)
		require.Len(t, out, 3)
		assert.Equal(t, []int32{2, 3, 4}, []int32{out[0].Number, out[1].Number, out[2].Number})
		assert.Equal(t, [2]int64{6, 1}, [2]int64{out[0].TasksCount, out[0].DoneTasksCount})
		assert.Equal(t, [2]int64{0, 0}, [2]int64{out[1].TasksCount, out[1].DoneTasksCount})
		assert.Equal(t, [2]int64{1, 0}, [2]int64{out[2].TasksCount, out[2].DoneTasksCount})
	})

	t.Run("a page past the end runs no query", func(t *testing.T) {
		i, m := getInstance(t)
		expectProjectSprints(m, pid, true, 1)

		out, total, err := i.ListSprints(t.Context(), pid, projects.ListSprintsParams{Limit: 10, Offset: 5})
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		assert.Empty(t, out)
	})

	t.Run("disabled sprints", func(t *testing.T) {
		i, m := getInstance(t)
		expectProjectSprints(m, pid, false, 1)

		_, _, err := i.ListSprints(t.Context(), pid, projects.ListSprintsParams{Limit: 10})
		require.ErrorIs(t, err, projects.ErrSprintsDisabled)
	})
}

func Test_Instance_CloseSprint(t *testing.T) {
	pid, actor := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("moves open tasks, advances the sprint and records the close", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectLockProject(m, pid)
		expectSelectSprintProject(m, pid, true, 2)
		m.write.ExpectExec("-- name: MoveSprintOpenTasks").
			WithArgs(pid, int32(2)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 4))
		m.write.ExpectQuery("-- name: AdvanceProjectSprint").
			WithArgs(pid, int32(2)).
			WillReturnRows(m.write.NewRows([]string{"current_sprint"}).AddRow(int32(3)))
		expectCountSprintTasks(m.write, pid, []int32{3}, [3]int64{3, 4, 0})
		expectActivityTask(t, m, pid, pid, actor,
			repository.ProjectActivitySubjectSprint, repository.ProjectActivityActionComplete, "2")
		// Closing sprint 2 starts sprint 3.
		expectActivityTask(t, m, pid, pid, actor,
			repository.ProjectActivitySubjectSprint, repository.ProjectActivityActionCreate, "3")
		m.write.ExpectCommit()
		expectInvalidateProjectCache(t, m, pid)

		out, err := i.CloseSprint(t.Context(), pid, &actor)
		require.NoError(t, err)
		assert.Equal(t, projects.Sprint{
			Number: 3, StartDate: day(time.November, 30), EndDate: day(time.December, 13), Current: true,
			TasksCount: 4,
		}, out)
	})

	t.Run("disabled sprints", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectLockProject(m, pid)
		expectSelectSprintProject(m, pid, false, 1)
		m.write.ExpectRollback()

		_, err := i.CloseSprint(t.Context(), pid, &actor)
		require.ErrorIs(t, err, projects.ErrSprintsDisabled)
	})

	t.Run("a concurrent close already advanced the sprint", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectLockProject(m, pid)
		expectSelectSprintProject(m, pid, true, 2)
		m.write.ExpectExec("-- name: MoveSprintOpenTasks").
			WithArgs(pid, int32(2)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 0))
		m.write.ExpectQuery("-- name: AdvanceProjectSprint").
			WithArgs(pid, int32(2)).
			WillReturnError(pgx.ErrNoRows)
		m.write.ExpectRollback()

		_, err := i.CloseSprint(t.Context(), pid, &actor)
		require.ErrorIs(t, err, projects.ErrSprintAlreadyClosed)
	})
}

func Test_Instance_TaskSprint(t *testing.T) {
	pid, actor := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("a task cannot be created in a closed sprint", func(t *testing.T) {
		i, m := getInstance(t)
		sprint := int32(1)

		m.write.ExpectBegin()
		expectProjectSprints(m, pid, true, 2)
		m.write.ExpectRollback()

		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{Project: pid, Name: "T", Sprint: &sprint})
		require.ErrorIs(t, err, projects.ErrClosedSprint)
	})

	t.Run("a task cannot be planned while sprints are disabled", func(t *testing.T) {
		i, m := getInstance(t)
		sprint := int32(1)

		m.write.ExpectBegin()
		expectProjectSprints(m, pid, false, 1)
		m.write.ExpectRollback()

		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{Project: pid, Name: "T", Sprint: &sprint})
		require.ErrorIs(t, err, projects.ErrSprintsDisabled)
	})

	t.Run("a sub-task cannot be planned in a sprint", func(t *testing.T) {
		i, m := getInstance(t)
		parent, sprint := types.NewIDV7Random(), int32(1)

		m.write.ExpectBegin()
		expectSelectTask(m, taskFixture{id: parent, project: pid})
		m.write.ExpectRollback()

		_, err := i.CreateTask(t.Context(), projects.CreateTaskParams{
			Project: pid, Name: "S", ParentTask: &parent, Sprint: &sprint,
		})
		require.ErrorIs(t, err, projects.ErrSprintOnSubTask)
	})

	t.Run("updating the sprint records a sprint activity", func(t *testing.T) {
		i, m := getInstance(t)
		tid, sprint := types.NewIDV7Random(), int32(3)

		m.write.ExpectBegin()
		expectSelectTask(m, taskFixture{id: tid, project: pid})
		expectProjectSprints(m, pid, true, 2)
		m.write.ExpectQuery("-- name: UpdateTask").
			WithArgs(tid, pgtype.Text{}, types.NullIDV7{},
				false, types.NullIDV7{}, false, types.NullIDV7{}, false, pgtype.Timestamptz{},
				false, types.NullIDV7{}, false, db.FromInt4(3), pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(tid, pid, types.NullIDV7{}, "T", types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1),
					db.FromInt4(3), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		expectMovedEvents(
			t,
			m,
			taskFixture{id: tid, project: pid},
			actor,
			repository.ProjectActivitySubjectTask,
			"sprint",
		)
		m.write.ExpectCommit()

		out, err := i.UpdateTask(t.Context(), tid, projects.UpdateTaskParams{
			Sprint: types.Patch[int32]{Set: true, Value: &sprint}, Actor: &actor,
		})
		require.NoError(t, err)
		require.NotNil(t, out.Sprint)
		assert.Equal(t, int32(3), *out.Sprint)
	})

	t.Run("a batch holding a sub-task is refused and rolled back", func(t *testing.T) {
		i, m := getInstance(t)
		top, sub, parent, sprint := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random(), int32(2)

		m.write.ExpectBegin()
		expectProjectSprints(m, pid, true, 2)
		m.write.ExpectQuery("-- name: UpdateTasksBatch").
			WithArgs(pid, false, types.NullIDV7{}, false, pgtype.Timestamptz{}, false, types.NullIDV7{}, false, db.FromInt4(2),
				pgtype.Bool{}, pgtype.Bool{}, types.NullIDV7{}, pgtype.Text{}, []types.IDV7{top, sub}).
			WillReturnRows(m.write.NewRows(taskRowColumns).
				AddRow(top, pid, types.NullIDV7{}, "T", types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1), db.FromInt4(2), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false).
				AddRow(sub, pid, types.NewNullIDV7FromIDV7(&parent), "S", types.NullIDV7{}, types.NullIDV7{},
					pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
					types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(2), db.FromInt4(2), types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false),
			)
		m.write.ExpectRollback()

		_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project: pid, TaskIDs: []types.IDV7{top, sub},
			Sprint: types.Patch[int32]{Set: true, Value: &sprint},
		})
		require.ErrorIs(t, err, projects.ErrSprintOnSubTask)
	})

	t.Run("a batch cannot plan tasks in a closed sprint", func(t *testing.T) {
		i, m := getInstance(t)
		sprint := int32(1)

		m.write.ExpectBegin()
		expectProjectSprints(m, pid, true, 2)
		m.write.ExpectRollback()

		_, err := i.BulkUpdateTasks(t.Context(), projects.BulkUpdateTasksParams{
			Project: pid, TaskIDs: []types.IDV7{types.NewIDV7Random()},
			Sprint: types.Patch[int32]{Set: true, Value: &sprint},
		})
		require.ErrorIs(t, err, projects.ErrClosedSprint)
	})
}

func Test_Instance_BoardSprints(t *testing.T) {
	pid, owner := types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("sprints are deduplicated and stored", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectProjectSprints(m, pid, true, 1)
		expectSlugPick(m, pid, "b")
		m.write.ExpectQuery("-- name: InsertProjectBoard").
			WithArgs(pid, owner, "B", false, []types.IDV7{}, []types.IDV7{}, false, false, false, "b",
				[]types.IDV7{}, []int32{2, 1}, true, []byte(nil)).
			WillReturnRows(boardRow(m, projects.Board{
				ID: types.NewIDV7Random(), Project: pid, Name: "B", Slug: "b",
				Statuses: []types.IDV7{}, Assignees: []types.IDV7{}, Milestones: []types.IDV7{},
				Sprints: []int32{2, 1}, CurrentSprint: true,
			}))
		m.write.ExpectCommit()

		out, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{
			Project: pid, Owner: owner, Name: "B", Sprints: []int32{2, 1, 2}, CurrentSprint: true,
		})
		require.NoError(t, err)
		assert.Equal(t, []int32{2, 1}, out.Sprints)
		assert.True(t, out.CurrentSprint)
	})

	t.Run("a sprint filter is refused while sprints are disabled", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectProjectSprints(m, pid, false, 1)
		m.write.ExpectRollback()

		_, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{
			Project: pid, Owner: owner, Name: "B", CurrentSprint: true,
		})
		require.ErrorIs(t, err, projects.ErrSprintsDisabled)
	})

	t.Run("a sprint number below 1 is refused", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		m.write.ExpectRollback()

		_, err := i.CreateBoard(t.Context(), projects.CreateBoardParams{
			Project: pid, Owner: owner, Name: "B", Sprints: []int32{0},
		})
		require.ErrorIs(t, err, projects.ErrInvalidSprint)
	})
}
