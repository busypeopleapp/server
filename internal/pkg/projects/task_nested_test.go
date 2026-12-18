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
)

func Test_Instance_ListTasksNested(t *testing.T) {
	pid := types.NewIDV7Random()
	now := time.Now().UTC()
	row := func(rows *pgxmock.Rows, id types.IDV7, parent types.NullIDV7, total int64, matches bool) *pgxmock.Rows {
		return rows.AddRow(id, pid, parent, "T",
			types.NullIDV7{}, types.NullIDV7{},
			pgtype.Timestamptz{}, pgtype.Timestamptz{}, pgtype.Timestamptz{},
			types.NullIDV7{}, now, now, types.NullIDV7{}, int32(0), types.NullIDV7{}, taskWorkspace, int64(1),
			pgtype.Int4{}, types.NullIDV7{}, pgtype.Text{}, types.NullIDV7{}, pgtype.Text{}, false,
			int64(0), int64(0), int64(0), total, matches)
	}

	t.Run("groups the matching sub-tasks under their parents", func(t *testing.T) {
		i, m := getInstance(t)
		a, b := types.NewIDV7Random(), types.NewIDV7Random()
		a1, a2 := types.NewIDV7Random(), types.NewIDV7Random()

		m.read.ExpectQuery("-- name: SelectTasks").
			WithArgs(pid, int32(20), int32(0), db.FromBool(true), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				pgxmock.AnyArg(), db.FromBool(true), types.NullIDV7{}, pgtype.Bool{}, []types.IDV7(nil),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(row(row(m.read.NewRows(taskListColumns), a, types.NullIDV7{}, 2, false),
				b, types.NullIDV7{}, 2, true))
		m.read.ExpectQuery("-- name: SelectTasks").
			WithArgs(pid, int32(2147483647), int32(0), pgtype.Bool{}, pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(),
				db.FromString("position"), pgtype.Bool{}, db.FromBool(true), types.NullIDV7{}, pgtype.Bool{},
				[]types.IDV7{a, b},
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(),
				pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnRows(row(row(m.read.NewRows(taskListColumns), a1, types.NewNullIDV7FromIDV7(&a), 2, true),
				a2, types.NewNullIDV7FromIDV7(&a), 2, true))

		out, total, err := i.ListTasksNested(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20, TopLevelOnly: true, Order: projects.OrderTasksName,
		})
		require.NoError(t, err)
		assert.Equal(t, int64(2), total)
		require.Len(t, out, 2)
		assert.Equal(t, a, out[0].ID)
		assert.False(t, out[0].Matches)
		require.Len(t, out[0].SubTasks, 2)
		assert.Equal(t, a1, out[0].SubTasks[0].ID)
		assert.Equal(t, a2, out[0].SubTasks[1].ID)
		assert.Equal(t, b, out[1].ID)
		assert.True(t, out[1].Matches)
		assert.Empty(t, out[1].SubTasks)
		require.NoError(t, m.read.ExpectationsWereMet())
	})

	t.Run("with_sub_tasks filters the top-level rows, not the sub-tasks", func(t *testing.T) {
		i, m := getInstance(t)
		a, a1 := types.NewIDV7Random(), types.NewIDV7Random()
		// The arguments of SelectTasks, with_sub_tasks (index 6) aside.
		args := func(withSubTasks pgtype.Bool) []any {
			list := make([]any, 32)
			for k := range list {
				list[k] = pgxmock.AnyArg()
			}
			list[6] = withSubTasks
			return list
		}

		m.read.ExpectQuery("-- name: SelectTasks").WithArgs(args(db.FromBool(true))...).
			WillReturnRows(row(m.read.NewRows(taskListColumns), a, types.NullIDV7{}, 1, true))
		m.read.ExpectQuery("-- name: SelectTasks").WithArgs(args(pgtype.Bool{})...).
			WillReturnRows(row(m.read.NewRows(taskListColumns), a1, types.NewNullIDV7FromIDV7(&a), 1, true))

		out, _, err := i.ListTasksNested(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20, WithSubTasks: new(true),
		})
		require.NoError(t, err)
		require.Len(t, out, 1)
		require.Len(t, out[0].SubTasks, 1)
		require.NoError(t, m.read.ExpectationsWereMet())
	})

	t.Run("no rows skips the sub-tasks query", func(t *testing.T) {
		i, m := getInstance(t)
		anyArgs := make([]any, 32)
		for k := range anyArgs {
			anyArgs[k] = pgxmock.AnyArg()
		}
		m.read.ExpectQuery("-- name: SelectTasks").WithArgs(anyArgs...).WillReturnRows(m.read.NewRows(taskListColumns))

		out, total, err := i.ListTasksNested(t.Context(), projects.ListTasksParams{Project: pid, Limit: 20})
		require.NoError(t, err)
		assert.Empty(t, out)
		assert.Zero(t, total)
		require.NoError(t, m.read.ExpectationsWereMet())
	})

	t.Run("sub_tasks_completed lists the completed sub-tasks, not the completed parents", func(t *testing.T) {
		i, m := getInstance(t)
		a, a1 := types.NewIDV7Random(), types.NewIDV7Random()
		// The arguments of SelectTasks, completed (index 22) aside.
		args := func(completed pgtype.Bool) []any {
			list := make([]any, 32)
			for k := range list {
				list[k] = pgxmock.AnyArg()
			}
			list[22] = completed
			return list
		}

		m.read.ExpectQuery("-- name: SelectTasks").WithArgs(args(pgtype.Bool{})...).
			WillReturnRows(row(m.read.NewRows(taskListColumns), a, types.NullIDV7{}, 1, true))
		m.read.ExpectQuery("-- name: SelectTasks").WithArgs(args(db.FromBool(true))...).
			WillReturnRows(row(m.read.NewRows(taskListColumns), a1, types.NewNullIDV7FromIDV7(&a), 1, true))

		out, _, err := i.ListTasksNested(t.Context(), projects.ListTasksParams{
			Project: pid, Limit: 20, SubTasksCompleted: true,
		})
		require.NoError(t, err)
		require.Len(t, out, 1)
		require.Len(t, out[0].SubTasks, 1)
		assert.Equal(t, a1, out[0].SubTasks[0].ID)
		require.NoError(t, m.read.ExpectationsWereMet())
	})

	t.Run("a parent filter is refused", func(t *testing.T) {
		i, _ := getInstance(t)
		parent := types.NewIDV7Random()
		_, _, err := i.ListTasksNested(t.Context(), projects.ListTasksParams{Project: pid, ParentTask: &parent})
		require.ErrorIs(t, err, projects.ErrNestedWithParent)
	})
}
