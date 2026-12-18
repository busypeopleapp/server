package mcp_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/mcp"
	"busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/pkg/types"
)

func Test_SearchTasks(t *testing.T) {
	t.Run("tasks of several projects, with their project's name and the excerpt in bold", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		web, api := types.NewIDV7Random(), types.NewIDV7Random()
		found := []projects.FoundTask{
			{
				Task:    projects.Task{ID: types.NewIDV7Random(), Project: web, Number: 4, Name: "Deploy"},
				Project: projects.ProjectRef{ID: web, Name: "Web"},
			},
			{
				Task:    projects.Task{ID: types.NewIDV7Random(), Project: api, Number: 9, Name: "Fix login"},
				Project: projects.ProjectRef{ID: api, Name: "API"},
				Excerpt: "fails at \x02deploy\x03 time",
			},
			{
				Task:    projects.Task{ID: types.NewIDV7Random(), Project: web, Number: 7, Name: "Deploy docs"},
				Project: projects.ProjectRef{ID: web, Name: "Web"},
			},
		}
		m.projects.On("SearchTasks", mock.Anything, mock.Anything, mock.MatchedBy(func(p projects.SearchTasksParams) bool {
			return p.Query == "deploy" && p.OpenOnly && p.Limit == 20 && p.Offset == 0
		})).
			Return(found, int64(3), nil).
			Once()
		m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, web).
			Return(testProject(t, web, false), nil).Once()
		m.projects.On("VisibleProject", mock.Anything, mock.Anything, mock.Anything, api).
			Return(testProject(t, api, false), nil).Once()
		m.expectNicknames(false)

		var out mcp.SearchTasksOutput
		res := call(t, h, "search_tasks", map[string]any{"query": "deploy", "open": true}, &out)
		require.False(t, res.IsError, toolText(res))
		assert.Equal(t, int64(3), out.Total)
		require.Len(t, out.Tasks, 3)
		assert.Equal(t, "#4", out.Tasks[0].Number)
		assert.Equal(t, "Web", out.Tasks[0].ProjectName)
		assert.Empty(t, out.Tasks[0].Excerpt)
		assert.Equal(t, "API", out.Tasks[1].ProjectName)
		assert.Equal(t, "fails at **deploy** time", out.Tasks[1].Excerpt)
		assert.Equal(t, "todo", out.Tasks[2].Status.ID)
	})

	t.Run("without a word, the call fails", func(t *testing.T) {
		h, m := getHandler(t)
		m.expectCaller(t, false, mcp.ScopeRead)
		m.expectToolCall()
		m.projects.On("SearchTasks", mock.Anything, mock.Anything, mock.Anything).
			Return([]projects.FoundTask(nil), int64(0), projects.ErrInvalidSearch).Once()

		res := call(t, h, "search_tasks", map[string]any{"query": "!!"}, nil)
		require.True(t, res.IsError)
		assert.Contains(t, toolText(res), "search for at least one word")
	})
}
