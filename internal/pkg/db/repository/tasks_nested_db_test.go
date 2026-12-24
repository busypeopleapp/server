package repository_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func TestSelectTasksNested_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := seed{t, tx}
	me := s.user()
	ws := s.workspace(me)
	p := s.project(ws, "Release", false, me)
	number := 0
	// task adds a task: a sub-task when parent is set, archived when
	// archived; sprint 0 is none.
	task := func(name string, parent *types.IDV7, sprint int32, archived bool) types.IDV7 {
		id := types.NewIDV7Random()
		number++
		s.exec(`INSERT INTO tasks (id, project, workspace, number, name, position, parent_task, sprint, archived_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, NULLIF($8::INTEGER, 0), CASE WHEN $9::BOOL THEN NOW() END)`,
			id, p, ws, number, name, number, types.NewNullIDV7FromIDV7(parent), sprint, archived)
		return id
	}
	parent := task("Parent", nil, 3, false)
	subAlpha := task("alpha one", &parent, 0, false)
	task("beta", &parent, 0, false)
	topAlpha := task("alpha top", nil, 4, false)
	archivedParent := task("Archived parent", nil, 0, true)
	subOfArchived := task("alpha under archived", &archivedParent, 0, false)

	type row struct {
		id      types.IDV7
		matches bool
	}
	list := func(params repository.SelectTasksParams) ([]row, int64) {
		t.Helper()
		params.Project, params.Limit = p, 50
		params.Name = db.FromString("alpha")
		params.Order = db.FromString("position")
		rows, err := repository.New(tx).SelectTasks(t.Context(), &params)
		require.NoError(t, err)
		out := make([]row, 0, len(rows))
		var total int64
		for _, r := range rows {
			out = append(out, row{r.Task.ID, r.Matches})
			total = r.FullCount
		}
		return out, total
	}
	nested := repository.SelectTasksParams{Nested: db.FromBool(true), InheritPlanning: db.FromBool(true)}

	t.Run("flat lists the matching tasks", func(t *testing.T) {
		got, _ := list(repository.SelectTasksParams{})
		assert.Equal(t, []row{{subAlpha, true}, {topAlpha, true}, {subOfArchived, true}}, got)
	})
	t.Run("nested lists top-level tasks, and the parents of matching sub-tasks", func(t *testing.T) {
		got, total := list(nested)
		assert.Equal(t, []row{{parent, false}, {topAlpha, true}}, got)
		assert.Equal(t, int64(2), total)
	})
	t.Run("a parent listed for its sub-tasks still passes archived", func(t *testing.T) {
		params := nested
		params.Archived = db.FromBool(true)
		got, _ := list(params)
		assert.Equal(t, []row{{parent, false}, {topAlpha, true}, {archivedParent, false}}, got)
	})
	t.Run("sub-tasks match sprints by their parent's", func(t *testing.T) {
		params := nested
		params.Sprint = []int32{3}
		got, _ := list(params)
		assert.Equal(t, []row{{parent, false}}, got)

		params.Sprint = []int32{4}
		got, _ = list(params)
		assert.Equal(t, []row{{topAlpha, true}}, got)

		// Planned in no sprint too: a sub-task whose parent is planned is not.
		params.WithSprint = db.FromBool(false)
		got, _ = list(params)
		assert.Equal(t, []row{{topAlpha, true}}, got)

		// The parent of "alpha under archived" is archived, in no sprint.
		params.Archived = db.FromBool(true)
		got, _ = list(params)
		assert.Equal(t, []row{{topAlpha, true}, {archivedParent, false}}, got)
	})
	t.Run("with_sub_tasks filters the rows: with nested, the top-level ones", func(t *testing.T) {
		params := nested
		params.WithSubTasks = db.FromBool(true)
		got, total := list(params)
		assert.Equal(t, []row{{parent, false}}, got)
		assert.Equal(t, int64(1), total)

		params.WithSubTasks = db.FromBool(false)
		got, _ = list(params)
		assert.Equal(t, []row{{topAlpha, true}}, got)

		got, _ = list(repository.SelectTasksParams{WithSubTasks: db.FromBool(false)})
		assert.Equal(t, []row{{subAlpha, true}, {topAlpha, true}, {subOfArchived, true}}, got)
	})
	t.Run("archived_only keeps the archived tasks only", func(t *testing.T) {
		got, _ := list(repository.SelectTasksParams{ArchivedOnly: db.FromBool(true)})
		assert.Empty(t, got)

		rows, err := repository.New(tx).SelectTasks(t.Context(), &repository.SelectTasksParams{
			Project: p, Limit: 50, ArchivedOnly: db.FromBool(true), TopLevelOnly: db.FromBool(true),
		})
		require.NoError(t, err)
		require.Len(t, rows, 1)
		assert.Equal(t, archivedParent, rows[0].Task.ID)
	})
	t.Run("parents reads the matching sub-tasks", func(t *testing.T) {
		got, _ := list(repository.SelectTasksParams{
			Parents:         []types.IDV7{parent, topAlpha},
			InheritPlanning: db.FromBool(true),
			Sprint:          []int32{3},
		})
		assert.Equal(t, []row{{subAlpha, true}}, got)
	})
}
