package projects_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// taskStatusColumns matches RETURNING * for tasks_statuses. The
// generated `TasksStatus` type orders columns as id, project, name,
// after_statuses, from_todo, color, created_at, updated_at,
// visual_editor_x, visual_editor_y — sqlc appends columns added by
// later migrations at the end of the SELECT list. Scan follows the
// SELECT-list order, so this list must mirror it.
var taskStatusColumns = []string{
	"id", "project", "name", "after_statuses", "from_todo",
	"color", "created_at", "updated_at", "visual_editor_x", "visual_editor_y", "project_group", "completes",
}

// expectStatusesScope stages the read of where a project's statuses come
// from: its group, and whether it inherits the group's.
func expectStatusesScope(m mocks, pid types.IDV7, group types.NullIDV7, inherits bool) {
	m.write.ExpectQuery("-- name: SelectProjectStatusesScope").
		WithArgs(pid).
		WillReturnRows(m.write.NewRows([]string{"project_group", "statuses_from_group"}).AddRow(group, inherits))
}

func Test_Instance_CreateTaskStatus(t *testing.T) {
	pid := types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("happy path from_todo only", func(t *testing.T) {
		i, m := getInstance(t)
		newID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectStatusesScope(m, pid, types.NullIDV7{}, false)
		m.write.ExpectQuery("-- name: InsertTaskStatus").
			WithArgs(types.NewNullIDV7FromIDV7(&pid), types.NullIDV7{}, "Open", true, pgtype.Text{Valid: true, String: "#0a0"}, []types.IDV7(nil), pgtype.Float8{}, pgtype.Float8{}, false).
			WillReturnRows(m.write.NewRows(taskStatusColumns).
				AddRow(newID, types.NewNullIDV7FromIDV7(&pid), "Open", []types.IDV7{}, true,
					pgtype.Text{
						Valid:  true,
						String: "#0a0",
					}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false),
			)
		m.write.ExpectCommit()

		s, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
			Project:  pid,
			Name:     "Open",
			Color:    "#0a0",
			FromTodo: true,
		})
		require.NoError(t, err)
		assert.Equal(t, newID, s.ID)
		assert.True(t, s.FromTodo)
		assert.Nil(t, s.VisualEditorX)
		assert.Nil(t, s.VisualEditorY)
	})

	t.Run("happy path with visual editor coordinates", func(t *testing.T) {
		i, m := getInstance(t)
		newID := types.NewIDV7Random()
		x, y := 12.5, -7.25

		m.write.ExpectBegin()
		expectStatusesScope(m, pid, types.NullIDV7{}, false)
		m.write.ExpectQuery("-- name: InsertTaskStatus").
			WithArgs(types.NewNullIDV7FromIDV7(&pid), types.NullIDV7{}, "Open", true, pgtype.Text{}, []types.IDV7(nil),
				pgtype.Float8{Valid: true, Float64: x}, pgtype.Float8{Valid: true, Float64: y}, false).
			WillReturnRows(m.write.NewRows(taskStatusColumns).
				AddRow(newID, types.NewNullIDV7FromIDV7(&pid), "Open", []types.IDV7{}, true, pgtype.Text{}, now, now,
					pgtype.Float8{
						Valid:   true,
						Float64: x,
					}, pgtype.Float8{Valid: true, Float64: y}, types.NullIDV7{}, false),
			)
		m.write.ExpectCommit()

		s, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
			Project:       pid,
			Name:          "Open",
			FromTodo:      true,
			VisualEditorX: &x,
			VisualEditorY: &y,
		})
		require.NoError(t, err)
		require.NotNil(t, s.VisualEditorX)
		require.NotNil(t, s.VisualEditorY)
		assert.InDelta(t, x, *s.VisualEditorX, 0)
		assert.InDelta(t, y, *s.VisualEditorY, 0)
	})

	t.Run("happy path with after_statuses validates references", func(t *testing.T) {
		// Provided after_statuses must all belong to the project. We
		// stub SelectTaskStatuses to return that one id so validation
		// passes, then expect the insert.
		i, m := getInstance(t)
		existingID := types.NewIDV7Random()
		newID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectStatusesScope(m, pid, types.NullIDV7{}, false)
		m.write.ExpectQuery("-- name: SelectTaskStatuses").
			WithArgs(pid).
			WillReturnRows(m.write.NewRows(taskStatusColumns).
				AddRow(existingID, types.NewNullIDV7FromIDV7(&pid), "todo", []types.IDV7{}, true, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false),
			)
		m.write.ExpectQuery("-- name: InsertTaskStatus").
			WithArgs(types.NewNullIDV7FromIDV7(&pid), types.NullIDV7{}, "Done", false, pgtype.Text{}, []types.IDV7{existingID}, pgtype.Float8{}, pgtype.Float8{}, false).
			WillReturnRows(m.write.NewRows(taskStatusColumns).
				AddRow(newID, types.NewNullIDV7FromIDV7(&pid), "Done", []types.IDV7{existingID}, false, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false),
			)
		m.write.ExpectCommit()

		s, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
			Project:       pid,
			Name:          "Done",
			AfterStatuses: []types.IDV7{existingID},
		})
		require.NoError(t, err)
		assert.Equal(t, []types.IDV7{existingID}, s.AfterStatuses)
	})

	t.Run("unreachable status rejected", func(t *testing.T) {
		// from_todo=false AND empty after_statuses → no source can
		// transition to it. Reject before any DB write.
		i, _ := getInstance(t)
		_, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
			Project: pid,
			Name:    "Orphan",
		})
		require.ErrorIs(t, err, projects.ErrUnreachableStatus)
	})

	t.Run("after_statuses ref outside project rejected", func(t *testing.T) {
		i, m := getInstance(t)
		strangerID := types.NewIDV7Random()

		m.write.ExpectBegin()
		expectStatusesScope(m, pid, types.NullIDV7{}, false)
		m.write.ExpectQuery("-- name: SelectTaskStatuses").
			WithArgs(pid).
			WillReturnRows(m.write.NewRows(taskStatusColumns)) // empty: no match for strangerID
		m.write.ExpectRollback()

		_, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
			Project:       pid,
			Name:          "Done",
			AfterStatuses: []types.IDV7{strangerID},
		})
		require.ErrorIs(t, err, projects.ErrInvalidStatusReference)
	})

	t.Run("empty name rejected", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
			Project:  pid,
			Name:     "",
			FromTodo: true,
		})
		require.ErrorIs(t, err, projects.ErrInvalidStatusName)
	})

	t.Run("unique violation maps to ErrUsedStatusName", func(t *testing.T) {
		i, m := getInstance(t)

		m.write.ExpectBegin()
		expectStatusesScope(m, pid, types.NullIDV7{}, false)
		m.write.ExpectQuery("-- name: InsertTaskStatus").
			WithArgs(types.NewNullIDV7FromIDV7(&pid), types.NullIDV7{}, "Open", true, pgtype.Text{}, []types.IDV7(nil), pgtype.Float8{}, pgtype.Float8{}, false).
			WillReturnError(testhelpers.ViolationErr())
		m.write.ExpectRollback()

		_, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
			Project:  pid,
			Name:     "Open",
			FromTodo: true,
		})
		require.ErrorIs(t, err, projects.ErrUsedStatusName)
	})
}

func Test_Instance_ListTaskStatuses(t *testing.T) {
	pid := types.NewIDV7Random()
	now := time.Now().UTC()

	i, m := getInstance(t)
	id1, id2 := types.NewIDV7Random(), types.NewIDV7Random()

	m.read.ExpectQuery("-- name: SelectTaskStatuses").
		WithArgs(pid).
		WillReturnRows(m.read.NewRows(taskStatusColumns).
			AddRow(id1, types.NewNullIDV7FromIDV7(&pid), "Open", []types.IDV7{}, true, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false).
			AddRow(id2, types.NewNullIDV7FromIDV7(&pid), "Done", []types.IDV7{id1}, false, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false),
		)

	out, err := i.ListTaskStatuses(t.Context(), pid)
	require.NoError(t, err)
	require.Len(t, out, 2)
	assert.Equal(t, "Open", out[0].Name)
	assert.True(t, out[0].FromTodo)
	assert.Equal(t, []types.IDV7{id1}, out[1].AfterStatuses)
}

func Test_Instance_DeleteTaskStatus(t *testing.T) {
	pid := types.NewIDV7Random()
	sid := types.NewIDV7Random()
	now := time.Now().UTC()

	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskStatusByID").
			WithArgs(sid).
			WillReturnRows(m.write.NewRows(taskStatusColumns).
				AddRow(sid, types.NewNullIDV7FromIDV7(&pid), "X", []types.IDV7{}, true, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false),
			)
		m.write.ExpectQuery("-- name: CountTasksWithStatus").
			WithArgs(types.NewNullIDV7FromIDV7(&sid)).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: CountStatusesReferencing").
			WithArgs(types.NewNullIDV7FromIDV7(&pid), types.NullIDV7{}, sid).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(0)))
		// Boards drop the status instead of blocking the delete.
		expectRemoveStatusFromBoards(m, pid, sid)
		m.write.ExpectExec("-- name: DeleteTaskStatus").
			WithArgs(sid).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectCommit()

		err := i.DeleteTaskStatus(t.Context(), sid)
		require.NoError(t, err)
	})

	t.Run("rejected when tasks still use it", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskStatusByID").
			WithArgs(sid).
			WillReturnRows(m.write.NewRows(taskStatusColumns).
				AddRow(sid, types.NewNullIDV7FromIDV7(&pid), "X", []types.IDV7{}, true, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false),
			)
		m.write.ExpectQuery("-- name: CountTasksWithStatus").
			WithArgs(types.NewNullIDV7FromIDV7(&sid)).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(3)))
		m.write.ExpectRollback()

		err := i.DeleteTaskStatus(t.Context(), sid)
		require.ErrorIs(t, err, projects.ErrTaskStatusInUse)
	})

	t.Run("rejected when another status references it", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectTaskStatusByID").
			WithArgs(sid).
			WillReturnRows(m.write.NewRows(taskStatusColumns).
				AddRow(sid, types.NewNullIDV7FromIDV7(&pid), "X", []types.IDV7{}, true, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false),
			)
		m.write.ExpectQuery("-- name: CountTasksWithStatus").
			WithArgs(types.NewNullIDV7FromIDV7(&sid)).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(0)))
		m.write.ExpectQuery("-- name: CountStatusesReferencing").
			WithArgs(types.NewNullIDV7FromIDV7(&pid), types.NullIDV7{}, sid).
			WillReturnRows(m.write.NewRows([]string{"count"}).AddRow(int64(2)))
		m.write.ExpectRollback()

		err := i.DeleteTaskStatus(t.Context(), sid)
		require.ErrorIs(t, err, projects.ErrTaskStatusReferenced)
	})
}

func Test_Instance_GetTaskStatus(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, m := getInstance(t)
		sid, pid := types.NewIDV7Random(), types.NewIDV7Random()
		now := time.Now().UTC()

		m.read.ExpectQuery("-- name: SelectTaskStatusByID").
			WithArgs(sid).
			WillReturnRows(m.read.NewRows(taskStatusColumns).
				AddRow(sid, types.NewNullIDV7FromIDV7(&pid), "Open", []types.IDV7{}, true, pgtype.Text{}, now, now, pgtype.Float8{}, pgtype.Float8{}, types.NullIDV7{}, false),
			)

		s, err := i.GetTaskStatus(t.Context(), sid)
		require.NoError(t, err)
		assert.Equal(t, sid, s.ID)
		assert.True(t, s.FromTodo)
	})

	t.Run("not found", func(t *testing.T) {
		i, m := getInstance(t)
		ghost := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectTaskStatusByID").
			WithArgs(ghost).
			WillReturnError(db.ErrNoRows)

		_, err := i.GetTaskStatus(t.Context(), ghost)
		require.ErrorIs(t, err, projects.ErrNoSuchTaskStatus)
	})
}

func Test_Instance_GroupTaskStatuses(t *testing.T) {
	pid, group := types.NewIDV7Random(), types.NewIDV7Random()
	now := time.Now().UTC()
	groupRow := func(rows *pgxmock.Rows, id types.IDV7, name string) *pgxmock.Rows {
		return rows.AddRow(id, types.NullIDV7{}, name, []types.IDV7{}, true, pgtype.Text{}, now, now,
			pgtype.Float8{}, pgtype.Float8{}, types.NewNullIDV7FromIDV7(&group), false)
	}

	t.Run("a group's status is created in the group, and its inheriting projects told", func(t *testing.T) {
		i, m := getInstance(t)
		m.live.ExpectedCalls = nil // Each event is expected.
		newID := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: InsertTaskStatus").
			WithArgs(types.NullIDV7{}, types.NewNullIDV7FromIDV7(&group), "Review", true, pgtype.Text{},
				[]types.IDV7(nil), pgtype.Float8{}, pgtype.Float8{}, false).
			WillReturnRows(groupRow(m.write.NewRows(taskStatusColumns), newID, "Review"))
		m.write.ExpectQuery("-- name: SelectGroupInheritingProjects").WithArgs(group).
			WillReturnRows(m.write.NewRows([]string{"id"}).AddRow(pid))
		expectProjectEvent(m, pid, projects.EventStatusCreated, nil)
		expectGroupEvent(m, group, projects.EventStatusesChanged)
		m.write.ExpectCommit()

		s, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
			Group: &group, Name: "Review", FromTodo: true,
		})
		require.NoError(t, err)
		assert.Equal(t, types.NewNullIDV7FromIDV7(&group), s.Group)
		assert.True(t, s.Project.Zero())
	})

	t.Run("a project using its group's statuses has none of its own to create", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectStatusesScope(m, pid, types.NewNullIDV7FromIDV7(&group), true)
		expectGroupRefs(m.read, group, "Design")
		m.write.ExpectRollback()

		_, err := i.CreateTaskStatus(t.Context(), projects.CreateTaskStatusParams{
			Project: pid, Name: "Review", FromTodo: true,
		})
		require.ErrorIs(t, err, projects.ErrTaskStatusManagedByGroup)
		var inherited *projects.InheritedError
		require.ErrorAs(t, err, &inherited)
		assert.Equal(t, "Design", inherited.Group.Name)
	})

	t.Run("a project's routes reach its own statuses, not its group's", func(t *testing.T) {
		i, m := getInstance(t)
		sid := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectTaskStatusOfProject").WithArgs(pid, sid).
			WillReturnRows(groupRow(m.read.NewRows(taskStatusColumns), sid, "Review"))
		expectGroupRefs(m.read, group, "Platform")

		_, err := i.OwnTaskStatus(t.Context(), pid, sid)
		require.ErrorIs(t, err, projects.ErrTaskStatusManagedByGroup)
		var inherited *projects.InheritedError
		require.ErrorAs(t, err, &inherited)
		assert.Equal(t, "Platform", inherited.Group.Name)
	})

	t.Run("a group's routes reach its statuses only", func(t *testing.T) {
		i, m := getInstance(t)
		sid := types.NewIDV7Random()
		m.read.ExpectQuery("-- name: SelectTaskStatusByID").WithArgs(sid).
			WillReturnRows(groupRow(m.read.NewRows(taskStatusColumns), sid, "Review"))
		s, err := i.GroupTaskStatus(t.Context(), group, sid)
		require.NoError(t, err)
		assert.Equal(t, sid, s.ID)

		m.read.ExpectQuery("-- name: SelectTaskStatusByID").WithArgs(sid).
			WillReturnRows(groupRow(m.read.NewRows(taskStatusColumns), sid, "Review"))
		_, err = i.GroupTaskStatus(t.Context(), types.NewIDV7Random(), sid)
		require.ErrorIs(t, err, projects.ErrNoSuchTaskStatus)
	})

	t.Run("lists a group's statuses", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectGroupTaskStatuses").WithArgs(group).
			WillReturnRows(groupRow(m.read.NewRows(taskStatusColumns), types.NewIDV7Random(), "Review"))
		list, err := i.ListGroupTaskStatuses(t.Context(), group)
		require.NoError(t, err)
		require.Len(t, list, 1)
		assert.Equal(t, "Review", list[0].Name)
	})
}
