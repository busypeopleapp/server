package labels_test

import (
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

// anyArgs are n arguments of any value.
func anyArgs(n int) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = pgxmock.AnyArg()
	}
	return out
}

// uniqueViolation is the error of a unique constraint or index.
func uniqueViolation(constraint string) error {
	return &pgconn.PgError{Code: "23505", ConstraintName: constraint}
}

func Test_Instance_CreateCategory(t *testing.T) {
	project := types.NewIDV7Random()
	scope := labels.Scope{Workspace: types.NewIDV7Random(), Project: &project}

	t.Run("a category gets the default color and priority", func(t *testing.T) {
		i, m := getInstance(t)
		id := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectProjectGroup(m, project, nil)
		m.write.ExpectQuery("-- name: InsertLabelKey").
			WithArgs(types.NewNullIDV7FromIDV7(&project), types.NullIDV7{}, scope.Workspace, "customer-success",
				pgxmock.AnyArg(), pgxmock.AnyArg(), labels.DefaultColor, int16(labels.DefaultPriority), false).
			WillReturnRows(categoryRow(id, scope, "customer-success", false))
		m.write.ExpectCommit()

		got, err := i.CreateCategory(t.Context(), scope, labels.CategoryParams{Name: " customer-success "})
		require.NoError(t, err)
		assert.Equal(t, id, got.ID)
		assert.Equal(t, scope, got.Scope)
		assert.Equal(t, labels.DefaultColor, got.Color)
	})

	t.Run("invalid fields are refused before writing", func(t *testing.T) {
		i, _ := getInstance(t)
		for params, want := range map[*labels.CategoryParams]error{
			{Name: "two words"}:                    labels.ErrInvalidName,
			{Name: "ok", Short: "toolong"}:         labels.ErrInvalidShort,
			{Name: "ok", Color: "red"}:             labels.ErrInvalidColor,
			{Name: "ok", Priority: new(int16(6))}:  labels.ErrInvalidPriority,
			{Name: "ok", Priority: new(int16(-1))}: labels.ErrInvalidPriority,
		} {
			_, err := i.CreateCategory(t.Context(), scope, *params)
			assert.ErrorIs(t, err, want)
		}
	})

	t.Run("used names and short names", func(t *testing.T) {
		for constraint, want := range map[string]error{
			"labels_keys_name_unique":  labels.ErrUsedName,
			"labels_keys_short_unique": labels.ErrUsedShort,
		} {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			expectProjectGroup(m, project, nil)
			m.write.ExpectQuery("-- name: InsertLabelKey").
				WithArgs(anyArgs(9)...).
				WillReturnError(uniqueViolation(constraint))
			m.write.ExpectRollback()
			_, err := i.CreateCategory(t.Context(), scope, labels.CategoryParams{Name: "area", Short: "AR"})
			assert.ErrorIs(t, err, want)
		}
	})

	t.Run("a project's names are unique with its group's", func(t *testing.T) {
		group := types.NewIDV7Random()
		for used, want := range map[[2]bool]error{{true, false}: labels.ErrUsedName, {false, true}: labels.ErrUsedShort} {
			i, m := getInstance(t)
			m.write.ExpectBegin()
			expectProjectGroup(m, project, &group)
			expectNamesUsed(m, group, []any{db.FromString("area"), db.FromString("AR"), types.NullIDV7{}, false, group},
				used[0], used[1])
			m.write.ExpectRollback()

			_, err := i.CreateCategory(t.Context(), scope, labels.CategoryParams{Name: "area", Short: "AR"})
			assert.ErrorIs(t, err, want)
		}
	})

	t.Run("a group's category is checked against its projects' names", func(t *testing.T) {
		i, m := getInstance(t)
		group, id := types.NewIDV7Random(), types.NewIDV7Random()
		groupScope := labels.GroupScope(group)
		m.write.ExpectBegin()
		expectNamesUsed(
			m,
			group,
			[]any{db.FromString("area"), pgtype.Text{}, types.NullIDV7{}, true, group},
			false,
			false,
		)
		m.write.ExpectQuery("-- name: InsertLabelKey").
			WithArgs(types.NullIDV7{}, types.NewNullIDV7FromIDV7(&group), types.IDV7{}, "area",
				pgxmock.AnyArg(), pgxmock.AnyArg(), labels.DefaultColor, int16(labels.DefaultPriority), false).
			WillReturnRows(categoryRow(id, groupScope, "area", false))
		m.write.ExpectCommit()

		got, err := i.CreateCategory(t.Context(), groupScope, labels.CategoryParams{Name: "area"})
		require.NoError(t, err)
		assert.Equal(t, groupScope, got.Scope)
	})
}

func Test_Instance_UpdateCategory(t *testing.T) {
	workspace, project := types.NewIDV7Random(), types.NewIDV7Random()
	scope := labels.Scope{Workspace: workspace, Project: &project}
	id := types.NewIDV7Random()

	t.Run("a category of another scope does not exist", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectProjectGroup(m, project, nil)
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(id).
			WillReturnRows(categoryRow(id, labels.Scope{Workspace: workspace}, "area", true))
		m.write.ExpectRollback()

		_, err := i.UpdateCategory(t.Context(), scope, id, labels.CategoryUpdate{Name: new("zone")})
		require.ErrorIs(t, err, labels.ErrNoSuchCategory)
	})

	t.Run("multiple cannot be turned off while an item has several values", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(id).
			WillReturnRows(categoryRow(id, scope, "area", true))
		m.write.ExpectQuery("-- name: HasLabelKeySeveralValues").WithArgs(id).
			WillReturnRows(pgxmock.NewRows([]string{"several"}).AddRow(true))
		m.write.ExpectRollback()

		_, err := i.UpdateCategory(t.Context(), scope, id, labels.CategoryUpdate{Multiple: new(false)})
		require.ErrorIs(t, err, labels.ErrSeveralValues)
	})

	t.Run("an update returns the category with its values", func(t *testing.T) {
		i, m := getInstance(t)
		value := labels.Value{ID: types.NewIDV7Random(), Category: id, Name: "api"}
		m.write.ExpectBegin()
		expectProjectGroup(m, project, nil)
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(id).
			WillReturnRows(categoryRow(id, scope, "area", false))
		m.write.ExpectQuery("-- name: UpdateLabelKey").
			WithArgs(db.FromString("zone"), db.FromString(""), pgtype.Text{}, db.FromString(labels.DefaultColor),
				pgtype.Int2{}, pgtype.Bool{}, id).
			WillReturnRows(categoryRow(id, scope, "zone", false))
		m.write.ExpectQuery("-- name: SelectLabelValuesOfCategory").WithArgs(id).WillReturnRows(valueRows(value))
		m.write.ExpectCommit()

		got, err := i.UpdateCategory(t.Context(), scope, id, labels.CategoryUpdate{
			Name: new(" zone "), Short: new(" "), Color: new(""),
		})
		require.NoError(t, err)
		assert.Equal(t, "zone", got.Name)
		require.Len(t, got.Values, 1)
		assert.Equal(t, "api", got.Values[0].Name)
	})

	t.Run("a category of the project's group is managed by the group", func(t *testing.T) {
		i, m := getInstance(t)
		group := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(id).
			WillReturnRows(categoryRow(id, labels.Scope{Workspace: workspace, Group: &group}, "area", false))
		m.write.ExpectQuery("-- name: SelectLabelsProjectGroup").WithArgs(project).
			WillReturnRows(pgxmock.NewRows([]string{"project_group"}).AddRow(types.NewNullIDV7FromIDV7(&group)))
		m.write.ExpectRollback()

		_, err := i.UpdateCategory(t.Context(), scope, id, labels.CategoryUpdate{Color: new("#aabbcc")})
		require.ErrorIs(t, err, labels.ErrCategoryManagedByGroup)
		managed, ok := errors.AsType[*labels.ManagedByGroupError](err)
		require.True(t, ok)
		assert.Equal(t, group, managed.Group)
	})

	t.Run("a category of another group does not exist", func(t *testing.T) {
		i, m := getInstance(t)
		group, other := types.NewIDV7Random(), types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(id).
			WillReturnRows(categoryRow(id, labels.Scope{Workspace: workspace, Group: &other}, "area", false))
		m.write.ExpectQuery("-- name: SelectLabelsProjectGroup").WithArgs(project).
			WillReturnRows(pgxmock.NewRows([]string{"project_group"}).AddRow(types.NewNullIDV7FromIDV7(&group)))
		m.write.ExpectRollback()

		_, err := i.UpdateCategory(t.Context(), scope, id, labels.CategoryUpdate{Color: new("#aabbcc")})
		require.ErrorIs(t, err, labels.ErrNoSuchCategory)
	})

	t.Run("a rename is checked against the group, the category itself left out", func(t *testing.T) {
		i, m := getInstance(t)
		group := types.NewIDV7Random()
		m.write.ExpectBegin()
		expectProjectGroup(m, project, &group)
		m.write.ExpectQuery("-- name: LockLabelsProjectGroup").WithArgs(group).
			WillReturnRows(pgxmock.NewRows([]string{"id"}).AddRow(group))
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(id).
			WillReturnRows(categoryRow(id, scope, "area", false))
		m.write.ExpectQuery("-- name: SelectLabelKeyNamesUsed").
			WithArgs(db.FromString("zone"), pgtype.Text{}, types.NewNullIDV7FromIDV7(&id), false, group).
			WillReturnRows(pgxmock.NewRows([]string{"name_used", "short_used"}).AddRow(true, false))
		m.write.ExpectRollback()

		_, err := i.UpdateCategory(t.Context(), scope, id, labels.CategoryUpdate{Name: new("zone")})
		require.ErrorIs(t, err, labels.ErrUsedName)
	})
}

func Test_Instance_Category(t *testing.T) {
	workspace, project, group := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	scope := labels.ProjectScope(project)
	id := types.NewIDV7Random()

	t.Run("a project reads its group's categories", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectLabelKey").WithArgs(id).
			WillReturnRows(categoryRow(id, labels.Scope{Workspace: workspace, Group: &group}, "area", false))
		m.read.ExpectQuery("-- name: SelectLabelsProjectGroup").WithArgs(project).
			WillReturnRows(pgxmock.NewRows([]string{"project_group"}).AddRow(types.NewNullIDV7FromIDV7(&group)))
		m.read.ExpectQuery("-- name: SelectLabelValuesOfCategory").WithArgs(id).WillReturnRows(valueRows())

		got, err := i.Category(t.Context(), scope, id)
		require.NoError(t, err)
		assert.Equal(t, &group, got.Scope.Group)
	})

	t.Run("a group's category is not the pages'", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectLabelKey").WithArgs(id).
			WillReturnRows(categoryRow(id, labels.Scope{Workspace: workspace, Group: &group}, "area", false))

		_, err := i.Category(t.Context(), labels.PagesScope(workspace), id)
		require.ErrorIs(t, err, labels.ErrNoSuchCategory)
	})
}

func Test_Instance_Values(t *testing.T) {
	workspace := types.NewIDV7Random()
	scope := labels.Scope{Workspace: workspace}
	category := types.NewIDV7Random()
	first := labels.Value{ID: types.NewIDV7Random(), Category: category, Name: "draft", Position: 0}
	second := labels.Value{ID: types.NewIDV7Random(), Category: category, Name: "final", Position: 1}

	t.Run("a value is added last, its category locked", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(category).
			WillReturnRows(categoryRow(category, scope, "stage", false))
		m.write.ExpectQuery("-- name: InsertLabelValue").
			WithArgs(category, "final", pgxmock.AnyArg(), pgxmock.AnyArg(), "#aabbcc").
			WillReturnRows(valueRows(second))
		m.write.ExpectCommit()

		got, err := i.CreateValue(t.Context(), scope, category, labels.ValueParams{Name: "final", Color: "#AABBCC"})
		require.NoError(t, err)
		assert.Equal(t, int32(1), got.Position)
	})

	t.Run("a value moves within its category", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectLabelValue").WithArgs(second.ID).WillReturnRows(valueRows(second))
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(category).
			WillReturnRows(categoryRow(category, scope, "stage", false))
		m.write.ExpectQuery("-- name: SelectLabelValuesOfCategory").WithArgs(category).
			WillReturnRows(valueRows(first, second))
		m.write.ExpectExec("-- name: MoveLabelValue").WithArgs(second.ID, int32(0), int32(1), category).
			WillReturnResult(pgxmock.NewResult("UPDATE", 2))
		moved := second
		moved.Position = 0
		m.write.ExpectQuery("-- name: UpdateLabelValue").
			WithArgs(anyArgs(5)...).
			WillReturnRows(valueRows(moved))
		m.write.ExpectCommit()

		got, err := i.UpdateValue(t.Context(), scope, second.ID, labels.ValueUpdate{Position: new(int32(0))})
		require.NoError(t, err)
		assert.Equal(t, int32(0), got.Position)
	})

	t.Run("a position outside the category is refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectLabelValue").WithArgs(second.ID).WillReturnRows(valueRows(second))
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(category).
			WillReturnRows(categoryRow(category, scope, "stage", false))
		m.write.ExpectQuery("-- name: SelectLabelValuesOfCategory").WithArgs(category).
			WillReturnRows(valueRows(first, second))
		m.write.ExpectRollback()

		_, err := i.UpdateValue(t.Context(), scope, second.ID, labels.ValueUpdate{Position: new(int32(2))})
		require.ErrorIs(t, err, labels.ErrInvalidPosition)
	})

	t.Run("a value of another scope does not exist", func(t *testing.T) {
		i, m := getInstance(t)
		project := types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectLabelValue").WithArgs(first.ID).WillReturnRows(valueRows(first))
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(category).
			WillReturnRows(categoryRow(category, labels.Scope{Workspace: workspace, Project: &project}, "stage", false))
		m.write.ExpectRollback()

		require.ErrorIs(t, i.DeleteValue(t.Context(), scope, first.ID), labels.ErrNoSuchValue)
	})

	t.Run("a value of the project's group is managed by the group", func(t *testing.T) {
		i, m := getInstance(t)
		project, group := types.NewIDV7Random(), types.NewIDV7Random()
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectLabelValue").WithArgs(first.ID).WillReturnRows(valueRows(first))
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(category).
			WillReturnRows(categoryRow(category, labels.Scope{Workspace: workspace, Group: &group}, "stage", false))
		m.write.ExpectQuery("-- name: SelectLabelsProjectGroup").WithArgs(project).
			WillReturnRows(pgxmock.NewRows([]string{"project_group"}).AddRow(types.NewNullIDV7FromIDV7(&group)))
		m.write.ExpectRollback()

		err := i.DeleteValue(t.Context(), labels.ProjectScope(project), first.ID)
		require.ErrorIs(t, err, labels.ErrCategoryManagedByGroup)
	})

	t.Run("deleting a value closes the gap", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		m.write.ExpectQuery("-- name: SelectLabelValue").WithArgs(first.ID).WillReturnRows(valueRows(first))
		m.write.ExpectQuery("-- name: SelectLabelKeyForUpdate").WithArgs(category).
			WillReturnRows(categoryRow(category, scope, "stage", false))
		m.write.ExpectExec("-- name: DeleteLabelValue").WithArgs(first.ID).
			WillReturnResult(pgxmock.NewResult("DELETE", 1))
		m.write.ExpectExec("-- name: CloseLabelValueGap").WithArgs(category, int32(0)).
			WillReturnResult(pgxmock.NewResult("UPDATE", 1))
		m.write.ExpectCommit()

		require.NoError(t, i.DeleteValue(t.Context(), scope, first.ID))
	})
}

func Test_Instance_SetTaskLabels(t *testing.T) {
	workspace, project, task := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	scope := labels.Scope{Workspace: workspace, Project: &project}
	category := types.NewIDV7Random()
	high := labels.Value{ID: types.NewIDV7Random(), Category: category, Name: "high"}

	// expectCategories reads the scope's categories: priority, with high.
	expectCategories := func(m *mocks) {
		m.write.ExpectQuery("-- name: SelectLabelKeys").
			WithArgs(types.NewNullIDV7FromIDV7(&project), types.NullIDV7{}, scope.Workspace).
			WillReturnRows(categoryRow(category, scope, "priority", false))
		m.write.ExpectQuery("-- name: SelectLabelValuesOfScope").WithArgs(anyArgs(3)...).
			WillReturnRows(valueRows(high))
	}

	t.Run("labels replace the task's", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectCategories(m)
		m.write.ExpectExec("-- name: DeleteTaskLabels").WithArgs(task).WillReturnResult(pgxmock.NewResult("DELETE", 2))
		m.write.ExpectExec("-- name: InsertTaskLabels").
			WithArgs(task, []types.IDV7{category}, []types.IDV7{high.ID}).
			WillReturnResult(pgxmock.NewResult("INSERT", 1))
		m.write.ExpectCommit()

		got, err := i.SetTaskLabels(t.Context(), scope, task, []types.IDV7{high.ID, high.ID})
		require.NoError(t, err)
		assert.Equal(t, []labels.Label{{Category: category, Value: high.ID}}, got)
	})

	t.Run("values of another scope are refused", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectCategories(m)
		m.write.ExpectRollback()

		_, err := i.SetTaskLabels(t.Context(), scope, task, []types.IDV7{types.NewIDV7Random()})
		require.ErrorIs(t, err, labels.ErrNoSuchValue)
	})

	t.Run("the database's single-value check is reported", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		expectCategories(m)
		m.write.ExpectExec("-- name: DeleteTaskLabels").WithArgs(task).WillReturnResult(pgxmock.NewResult("DELETE", 0))
		m.write.ExpectExec("-- name: InsertTaskLabels").WithArgs(pgxmock.AnyArg(), pgxmock.AnyArg(), pgxmock.AnyArg()).
			WillReturnError(uniqueViolation("labels_single_value"))
		m.write.ExpectRollback()

		_, err := i.SetTaskLabels(t.Context(), scope, task, []types.IDV7{high.ID})
		require.ErrorIs(t, err, labels.ErrSingleValue)
	})

	t.Run("too many labels", func(t *testing.T) {
		i, _ := getInstance(t)
		values := make([]types.IDV7, 0, labels.MaxItemLabels+1)
		for range labels.MaxItemLabels + 1 {
			values = append(values, types.NewIDV7Random())
		}
		_, err := i.SetTaskLabels(t.Context(), scope, task, values)
		require.ErrorIs(t, err, labels.ErrTooManyLabels)
	})
}

func Test_Instance_Filter(t *testing.T) {
	scope := labels.Scope{Workspace: types.NewIDV7Random()}
	category := types.NewIDV7Random()
	final := labels.Value{ID: types.NewIDV7Random(), Category: category, Name: "final"}

	t.Run("a blank filter is none", func(t *testing.T) {
		i, _ := getInstance(t)
		got, err := i.Filter(t.Context(), scope, "  ")
		require.NoError(t, err)
		assert.Nil(t, got)
	})

	t.Run("a filter resolves against the scope", func(t *testing.T) {
		i, m := getInstance(t)
		m.read.ExpectQuery("-- name: SelectLabelKeys").
			WithArgs(types.NullIDV7{}, types.NullIDV7{}, scope.Workspace).
			WillReturnRows(categoryRow(category, scope, "stage", false))
		m.read.ExpectQuery("-- name: SelectLabelValuesOfScope").WithArgs(anyArgs(3)...).
			WillReturnRows(valueRows(final))

		got, err := i.Filter(t.Context(), scope, "stage::final")
		require.NoError(t, err)
		assert.Equal(t, &labels.Filter{
			Op: labels.OpTerm, Category: category, Kind: labels.KindAny, Values: []types.IDV7{final.ID},
		}, got)
	})

	t.Run("syntax errors come before reading categories", func(t *testing.T) {
		i, _ := getInstance(t)
		_, err := i.Filter(t.Context(), scope, "stage::")
		require.ErrorIs(t, err, labels.ErrInvalidFilter)
	})
}

func Test_Instance_ProjectCounts(t *testing.T) {
	i, m := getInstance(t)
	project, category, value := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	m.read.ExpectQuery("-- name: CountProjectTasksLabels").WithArgs(project).
		WillReturnRows(pgxmock.NewRows([]string{"kind", "id", "items"}).
			AddRow("value", value, int64(4)).
			AddRow("unset", category, int64(9)))

	got, err := i.ProjectCounts(t.Context(), project)
	require.NoError(t, err)
	assert.Equal(t, map[types.IDV7]int64{value: 4}, got.Values)
	assert.Equal(t, map[types.IDV7]int64{category: 9}, got.Unset)
}

func Test_Instance_GroupCounts(t *testing.T) {
	i, m := getInstance(t)
	group, project, category := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()
	m.read.ExpectQuery("-- name: CountProjectGroupTasksLabels").WithArgs([]types.IDV7{project}, group).
		WillReturnRows(pgxmock.NewRows([]string{"kind", "id", "items"}).AddRow("unset", category, int64(3)))

	got, err := i.GroupCounts(t.Context(), group, []types.IDV7{project})
	require.NoError(t, err)
	assert.Empty(t, got.Values)
	assert.Equal(t, map[types.IDV7]int64{category: 3}, got.Unset)
}

func Test_Instance_ProjectsCategories(t *testing.T) {
	i, m := getInstance(t)
	workspace, group := types.NewIDV7Random(), types.NewIDV7Random()
	first, second := types.NewIDV7Random(), types.NewIDV7Random()
	own, shared := types.NewIDV7Random(), types.NewIDV7Random()
	value := labels.Value{ID: types.NewIDV7Random(), Category: shared, Name: "high"}
	row := func(owner, id types.IDV7, scope labels.Scope, name string) []any {
		return []any{
			owner, id, workspace, types.NewNullIDV7FromIDV7(scope.Project), name, nil, nil, labels.DefaultColor,
			int16(labels.DefaultPriority), false, time.Now(), time.Now(), types.NewNullIDV7FromIDV7(scope.Group),
		}
	}
	groupScope := labels.Scope{Workspace: workspace, Group: &group}
	m.read.ExpectQuery("-- name: SelectProjectsLabelKeys").WithArgs([]types.IDV7{first, second}).
		WillReturnRows(pgxmock.NewRows(append([]string{"owner"}, categoryColumns...)).
			AddRow(row(first, own, labels.Scope{Workspace: workspace, Project: &first}, "area")...).
			AddRow(row(first, shared, groupScope, "priority")...).
			AddRow(row(second, shared, groupScope, "priority")...))
	m.read.ExpectQuery("-- name: SelectProjectsLabelValues").WithArgs([]types.IDV7{first, second}).
		WillReturnRows(valueRows(value))

	got, err := i.ProjectsCategories(t.Context(), []types.IDV7{first, second})
	require.NoError(t, err)
	require.Len(t, got[first], 2)
	require.Len(t, got[second], 1)
	assert.Equal(t, own, got[first][0].ID)
	assert.Equal(t, shared, got[second][0].ID)
	assert.Equal(t, &group, got[second][0].Scope.Group)
	require.Len(t, got[second][0].Values, 1)
	assert.Equal(t, value.ID, got[second][0].Values[0].ID)
}
