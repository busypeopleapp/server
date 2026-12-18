package projects_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleSearchTasks(t *testing.T) {
	wsID, userID, pid := types.NewIDV7Random(), types.NewIDV7Random(), types.NewIDV7Random()

	t.Run("the tasks found, with their project and excerpt", func(t *testing.T) {
		found := []projectsPkg.FoundTask{
			{
				Task:    projectsPkg.Task{ID: types.NewIDV7Random(), Project: pid, Name: "Deploy", Number: 4},
				Project: projectsPkg.ProjectRef{ID: pid, Name: "Web", Slug: "web"},
			},
			{
				Task:    projectsPkg.Task{ID: types.NewIDV7Random(), Project: pid, Name: "Fix login", Number: 9},
				Project: projectsPkg.ProjectRef{ID: pid, Name: "Web", Slug: "web"},
				Excerpt: "fails at \x02deploy\x03 time",
			},
		}
		r, m := getInstance(t)
		m.projects.On("SearchTasks", mock.Anything, mock.Anything, mock.MatchedBy(func(p projectsPkg.SearchTasksParams) bool {
			return p.Workspace == wsID && p.Query == "deploy" && p.OpenOnly && p.Limit == projects.SearchTasksPageSize
		}), mock.Anything).
			Return(found, int64(2), nil).
			Once()
		m.projects.On("ProjectsLabelCategories", mock.Anything, []types.IDV7{pid}, mock.Anything).
			Return(nil, nil).Once()

		in := projects.SearchTasksInput{Query: "deploy", Open: true}
		in.WorkspaceID, in.User = wsID, testhelpers.GetTestUser(t, userID)
		resp, err := r.HandleSearchTasks(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(projects.FoundTasksOutput)
		require.True(t, ok)
		require.Len(t, out.List, 2)

		raw, err := json.Marshal(out.List)
		require.NoError(t, err)
		var shape []map[string]any
		require.NoError(t, json.Unmarshal(raw, &shape))
		assert.Equal(t, map[string]any{"id": pid.String(), "name": "Web", "slug": "web"}, shape[0]["project"])
		assert.NotContains(t, shape[0], "excerpt", "no excerpt without a description match")
		assert.Equal(t, "fails at \x02deploy\x03 time", shape[1]["excerpt"])
	})

	t.Run("without a word, the request is invalid", func(t *testing.T) {
		r, m := getInstance(t)
		m.projects.On("SearchTasks", mock.Anything, mock.Anything, mock.Anything, mock.Anything).
			Return([]projectsPkg.FoundTask(nil), int64(0), projectsPkg.ErrInvalidSearch).Once()

		in := projects.SearchTasksInput{Query: "!!"}
		in.WorkspaceID, in.User = wsID, testhelpers.GetTestUser(t, userID)
		_, err := r.HandleSearchTasks(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})
}
