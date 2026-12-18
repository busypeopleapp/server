package projects_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleGet(t *testing.T) {
	wsID := types.NewIDV7Random()

	t.Run("happy path no name filter", func(t *testing.T) {
		r, m := getInstance(t)

		p1 := newProjectMock(t, types.NewIDV7Random(), wsID)
		p2 := newProjectMock(t, types.NewIDV7Random(), wsID)

		m.projects.On("List",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.ListParams) bool {
				return p.Workspace == wsID && p.Name == nil
			}),
			mock.Anything,
		).Return([]projectsPkg.Project{p1, p2}, int64(2), nil).Once()

		in := projects.GetInput{
			WorkspaceID: wsID}

		resp, err := r.HandleGet(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(projects.ProjectsOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 2)
	})

	t.Run("happy path with name filter forwards filter", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("List",
			mock.Anything,
			mock.MatchedBy(func(p projectsPkg.ListParams) bool {
				return p.Workspace == wsID && p.Name != nil && *p.Name == "alpha"
			}),
			mock.Anything,
		).Return([]projectsPkg.Project{}, int64(0), nil).Once()

		in := projects.GetInput{Name: "alpha",
			WorkspaceID: wsID}

		_, err := r.HandleGet(t.Context(), in)
		require.NoError(t, err)
	})

	t.Run("domain error bubbles wrapped", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("List", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, int64(0), assert.AnError).Once()

		in := projects.GetInput{
			WorkspaceID: wsID}

		_, err := r.HandleGet(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to list projects")
	})
}
