package labels_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/pashagolub/pgxmock/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/labels"
	"busypeople.tech/server/pkg/types"
)

// moveFixture is a project leaving group alpha for group beta. Alpha has
// area (front, back) and team (short "tm", value core).
type moveFixture struct {
	ws, project, alpha, beta types.IDV7
	area, front, back        types.IDV7
	team, core               types.IDV7
}

func newMoveFixture() moveFixture {
	id := types.NewIDV7Random
	return moveFixture{
		ws: id(), project: id(), alpha: id(), beta: id(),
		area: id(), front: id(), back: id(), team: id(), core: id(),
	}
}

// alphaCategories are alpha's categories, with their values.
func (f moveFixture) alphaCategories() []labels.Category {
	group := labels.Scope{Workspace: f.ws, Group: &f.alpha}
	return []labels.Category{
		{ID: f.area, Scope: group, Name: "area", Multiple: true, Values: []labels.Value{
			{ID: f.front, Category: f.area, Name: "front"},
			{ID: f.back, Category: f.area, Name: "back", Position: 1},
		}},
		{ID: f.team, Scope: group, Name: "team", Short: "tm", Values: []labels.Value{
			{ID: f.core, Category: f.team, Name: "core"},
		}},
	}
}

// expectCategories expects the read of a scope's categories, answering
// these.
func expectCategories(m *mocks, categories ...labels.Category) {
	keys := pgxmock.NewRows(categoryColumns)
	var values []labels.Value
	for _, c := range categories {
		var short any
		if c.Short != "" {
			short = db.NullString(c.Short)
		}
		keys.AddRow(c.ID, c.Scope.Workspace, types.NewNullIDV7FromIDV7(c.Scope.Project), c.Name, short, nil,
			labels.DefaultColor, int16(labels.DefaultPriority), c.Multiple, time.Now(), time.Now(),
			types.NewNullIDV7FromIDV7(c.Scope.Group))
		values = append(values, c.Values...)
	}
	m.write.ExpectQuery("-- name: SelectLabelKeys").WithArgs(anyArgs(3)...).WillReturnRows(keys)
	m.write.ExpectQuery("-- name: SelectLabelValuesOfScope").
		WithArgs(anyArgs(3)...).
		WillReturnRows(valueRows(values...))
}

// usage is a row of how the project's tasks use a category.
type usage struct {
	category types.IDV7
	tasks    int64
	used     []types.IDV7
	several  bool
}

// expectUsage expects the read of how the project's tasks use alpha's
// categories.
func (f moveFixture) expectUsage(m *mocks, rows ...usage) {
	out := pgxmock.NewRows([]string{"category", "tasks", "used_values", "several"})
	for _, u := range rows {
		out.AddRow(u.category, u.tasks, u.used, u.several)
	}
	m.write.ExpectQuery("-- name: SelectProjectLabelsUsageInGroup").WithArgs(f.project, f.alpha).WillReturnRows(out)
}

func Test_Instance_PlanGroupMove(t *testing.T) {
	t.Run("matches categories by name, copies the others, with their tasks and boards", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		betaArea := labels.Category{
			ID: types.NewIDV7Random(), Scope: labels.Scope{Workspace: f.ws, Group: &f.beta}, Name: "Area",
			Multiple: true,
		}
		betaArea.Values = []labels.Value{{ID: types.NewIDV7Random(), Category: betaArea.ID, Name: "Front"}}
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		expectCategories(m, betaArea)
		expectCategories(m) // The project has no category of its own.
		expectCategories(m, f.alphaCategories()...)
		f.expectUsage(m, usage{category: f.area, tasks: 3, used: []types.IDV7{f.front}})

		plan, err := i.PlanGroupMove(t.Context(), f.project, &f.alpha, &f.beta, [][]types.IDV7{{f.team}, {}}, tx)
		require.NoError(t, err)
		assert.Empty(t, plan.Conflicts)
		require.Len(t, plan.Categories, 2)
		assert.Equal(t, f.area, plan.Categories[0].Category.ID)
		require.NotNil(t, plan.Categories[0].Target)
		assert.Equal(t, betaArea.ID, plan.Categories[0].Target.ID)
		assert.Equal(t, int64(3), plan.Categories[0].Tasks)
		assert.Equal(t, int64(0), plan.Categories[0].Boards)
		assert.Equal(t, f.team, plan.Categories[1].Category.ID)
		assert.Nil(t, plan.Categories[1].Target, "copied")
		assert.Equal(t, int64(0), plan.Categories[1].Tasks)
		assert.Equal(t, int64(1), plan.Categories[1].Boards)
	})

	t.Run("lists every conflict, grouped by code", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		beta := labels.Scope{Workspace: f.ws, Group: &f.beta}
		betaArea := labels.Category{ID: types.NewIDV7Random(), Scope: beta, Name: "area"}
		betaArea.Values = []labels.Value{{ID: types.NewIDV7Random(), Category: betaArea.ID, Name: "front"}}
		squad := labels.Category{ID: types.NewIDV7Random(), Scope: beta, Name: "squad", Short: "TM"}
		zoneGroup := labels.Category{ID: types.NewIDV7Random(), Scope: beta, Name: "Zone"}
		zone := labels.Category{
			ID: types.NewIDV7Random(), Scope: labels.Scope{Workspace: f.ws, Project: &f.project}, Name: "zone",
		}
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		expectCategories(m, betaArea, squad, zoneGroup)
		// The project's own zone, beside alpha's categories.
		expectCategories(m, append([]labels.Category{zone}, f.alphaCategories()...)...)
		expectCategories(m, f.alphaCategories()...)
		f.expectUsage(m,
			usage{category: f.area, tasks: 2, used: []types.IDV7{f.front, f.back}, several: true},
			usage{category: f.team, tasks: 1, used: []types.IDV7{f.core}},
		)

		plan, err := i.PlanGroupMove(t.Context(), f.project, &f.alpha, &f.beta, nil, tx)
		require.NoError(t, err)
		assert.Equal(t, []labels.Conflict{
			{Code: labels.ConflictCategoryName, Names: []string{"zone"}},
			{Code: labels.ConflictShortName, Names: []string{"team"}},
			{Code: labels.ConflictValueMissing, Names: []string{"area::back"}},
			{Code: labels.ConflictSingleValue, Names: []string{"area"}},
		}, plan.Conflicts)
	})

	t.Run("leaving every group copies what the project uses, without conflict", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		expectCategories(m, f.alphaCategories()...)
		expectCategories(m, f.alphaCategories()...)
		f.expectUsage(m, usage{category: f.team, tasks: 1, used: []types.IDV7{f.core}})

		plan, err := i.PlanGroupMove(t.Context(), f.project, &f.alpha, nil, nil, tx)
		require.NoError(t, err)
		assert.Empty(t, plan.Conflicts)
		require.Len(t, plan.Categories, 1)
		assert.Equal(t, f.team, plan.Categories[0].Category.ID)
		assert.Nil(t, plan.Categories[0].Target)
	})

	t.Run("joining a group from none plans no category", func(t *testing.T) {
		i, m := getInstance(t)
		f := newMoveFixture()
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		expectCategories(m)
		expectCategories(m)

		plan, err := i.PlanGroupMove(t.Context(), f.project, nil, &f.beta, nil, tx)
		require.NoError(t, err)
		assert.Empty(t, plan.Categories)
		assert.Empty(t, plan.Conflicts)
	})
}

func Test_Instance_ApplyGroupMove(t *testing.T) {
	f := newMoveFixture()
	alpha := f.alphaCategories()
	betaArea := labels.Category{ID: types.NewIDV7Random(), Name: "area", Multiple: true}
	betaFront := types.NewIDV7Random()
	betaArea.Values = []labels.Value{{ID: betaFront, Category: betaArea.ID, Name: "FRONT"}}
	plan := &labels.GroupMove{
		Project: f.project, From: &f.alpha, To: &f.beta,
		Categories: []labels.CategoryMove{{Category: alpha[0], Target: &betaArea}, {Category: alpha[1]}},
	}
	teamCopy, coreCopy := types.NewIDV7Random(), types.NewIDV7Random()
	// expectCopy expects the copy of team, with core, into the project.
	expectCopy := func(m *mocks) {
		scope := labels.Scope{Workspace: f.ws, Project: &f.project}
		m.write.ExpectQuery("-- name: InsertLabelKey").
			WithArgs(types.NewNullIDV7FromIDV7(&f.project), types.NullIDV7{}, types.IDV7{}, "team",
				db.NullString("tm"), pgtype.Text{}, "", int16(0), false).
			WillReturnRows(categoryRow(teamCopy, scope, "team", false))
		m.write.ExpectQuery("-- name: InsertLabelValue").
			WithArgs(teamCopy, "core", pgtype.Text{}, pgtype.Text{}, "").
			WillReturnRows(valueRows(labels.Value{ID: coreCopy, Category: teamCopy, Name: "core"}))
	}

	t.Run("copies, relabels the tasks and drops what is left of the group", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		expectCopy(m)
		m.write.ExpectExec("-- name: RemapProjectTasksLabels").
			WithArgs(f.project, []types.IDV7{f.front, f.core}, []types.IDV7{betaArea.ID, teamCopy},
				[]types.IDV7{betaFront, coreCopy}).
			WillReturnResult(pgxmock.NewResult("UPDATE", 4))
		m.write.ExpectExec("-- name: DeleteProjectTasksLabelsOfGroup").WithArgs(f.project, f.alpha).
			WillReturnResult(pgxmock.NewResult("DELETE", 0))

		ids, err := i.ApplyGroupMove(t.Context(), plan, tx)
		require.NoError(t, err)
		assert.Equal(t, map[types.IDV7]types.IDV7{
			f.area: betaArea.ID, f.front: betaFront, f.team: teamCopy, f.core: coreCopy,
		}, ids)
	})

	t.Run("a task given a second value of a single value category meanwhile", func(t *testing.T) {
		i, m := getInstance(t)
		m.write.ExpectBegin()
		tx, err := m.write.Begin(t.Context())
		require.NoError(t, err)
		expectCopy(m)
		m.write.ExpectExec("-- name: RemapProjectTasksLabels").WithArgs(anyArgs(4)...).
			WillReturnError(uniqueViolation("labels_single_value"))

		_, err = i.ApplyGroupMove(t.Context(), plan, tx)
		require.ErrorIs(t, err, labels.ErrSingleValue)
	})
}

func Test_Filter_IDsAndRemap(t *testing.T) {
	id := types.NewIDV7Random
	a, b, va, vb, other := id(), id(), id(), id(), id()
	filter := &labels.Filter{Op: labels.OpAnd, Args: []*labels.Filter{
		{Category: a, Kind: labels.KindAny, Values: []types.IDV7{va}},
		{Op: labels.OpNot, Args: []*labels.Filter{{Category: b, Kind: labels.KindNone, Values: []types.IDV7{vb, va}}}},
		{Category: a, Kind: labels.KindSet},
	}}

	assert.Equal(t, []types.IDV7{a, va, b, vb}, filter.IDs())
	assert.Nil(t, (*labels.Filter)(nil).IDs())

	assert.Same(t, filter, filter.Remap(map[types.IDV7]types.IDV7{other: id()}), "unchanged")
	a2, vb2 := id(), id()
	remapped := filter.Remap(map[types.IDV7]types.IDV7{a: a2, vb: vb2})
	assert.Equal(t, []types.IDV7{a2, va, b, vb2}, remapped.IDs())
	assert.Equal(t, []types.IDV7{a, va, b, vb}, filter.IDs(), "the filter itself is kept")
	assert.Nil(t, (*labels.Filter)(nil).Remap(map[types.IDV7]types.IDV7{a: a2}))
}
