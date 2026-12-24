package projects_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

// A list of values with its tri-state at false gives the tasks matching
// either one; each alone filters as it says.
func Test_Instance_ListTasks_Without_SQL(t *testing.T) {
	tx := testhelpers.RealDBTx(t)
	s := newTasksSeed(t, tx)
	ada, bob := s.user(), s.user()
	p := s.project("Release", 2, false, ada, bob)
	doing, review := types.NewIDV7Random(), types.NewIDV7Random()
	beta, final := types.NewIDV7Random(), types.NewIDV7Random()
	for _, id := range []types.IDV7{doing, review} {
		s.exec(`INSERT INTO tasks_statuses (id, project, name) VALUES ($1, $2, $3)`, id, p, id.String())
	}
	for _, id := range []types.IDV7{beta, final} {
		s.exec(`INSERT INTO projects_milestones (id, project, name) VALUES ($1, $2, $3)`, id, p, id.String())
	}
	// "first" has the first value of each field, "second" the other one,
	// "bare" none.
	first := s.task(seedTask{name: "first", project: p, assignee: ada, sprint: 1})
	second := s.task(seedTask{name: "second", project: p, assignee: bob, sprint: 2})
	s.task(seedTask{name: "bare", project: p})
	s.exec(`UPDATE tasks SET status = $2, milestone = $3 WHERE id = $1`, first, doing, beta)
	s.exec(`UPDATE tasks SET status = $2, milestone = $3 WHERE id = $1`, second, review, final)
	i, _ := getInstance(t)

	fields := []struct {
		name string
		// filter keeps the first value when `list`, with the tri-state `with`.
		filter func(params *projects.ListTasksParams, list bool, with *bool)
	}{
		{"status", func(params *projects.ListTasksParams, list bool, with *bool) {
			if params.WithStatus = with; list {
				params.Status = []types.IDV7{doing}
			}
		}},
		{"milestone", func(params *projects.ListTasksParams, list bool, with *bool) {
			if params.WithMilestone = with; list {
				params.Milestone = []types.IDV7{beta}
			}
		}},
		{"sprint", func(params *projects.ListTasksParams, list bool, with *bool) {
			if params.WithSprint = with; list {
				params.Sprint = []int32{1}
			}
		}},
		{"assignee", func(params *projects.ListTasksParams, list bool, with *bool) {
			if params.Assigned = with; list {
				params.Assignee = []types.IDV7{ada}
			}
		}},
	}
	cases := []struct {
		name string
		list bool
		with *bool
		want []string
	}{
		{"no filter", false, nil, []string{"first", "second", "bare"}},
		{"the list alone", true, nil, []string{"first"}},
		{"without alone", false, new(false), []string{"bare"}},
		{"with any alone", false, new(true), []string{"first", "second"}},
		{"the list and without", true, new(false), []string{"first", "bare"}},
		{"the list and with any", true, new(true), []string{"first"}},
	}
	for _, f := range fields {
		for _, c := range cases {
			t.Run(f.name+": "+c.name, func(t *testing.T) {
				params := projects.ListTasksParams{Project: p, Limit: 10}
				f.filter(&params, c.list, c.with)
				got, total, err := i.ListTasks(t.Context(), params, tx)
				require.NoError(t, err)
				names := make([]string, 0, len(got))
				for _, task := range got {
					names = append(names, task.Name)
				}
				assert.ElementsMatch(t, c.want, names)
				assert.Equal(t, int64(len(c.want)), total)
			})
		}
	}

	t.Run("the filters of different fields still narrow each other", func(t *testing.T) {
		got, _, err := i.ListTasks(t.Context(), projects.ListTasksParams{
			Project: p, Limit: 10, Status: []types.IDV7{doing}, WithStatus: new(false), Assignee: []types.IDV7{ada},
		}, tx)
		require.NoError(t, err)
		require.Len(t, got, 1)
		assert.Equal(t, first, got[0].ID)
	})
}
