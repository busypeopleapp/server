package projects_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	projectsPkg "busypeople.tech/server/internal/pkg/projects"
	"busypeople.tech/server/internal/pkg/rest/resources/projects"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGetMy(t *testing.T) {
	wsID := types.NewIDV7Random()
	userID := types.NewIDV7Random()

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		activeAt := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
		p := newProjectMock(t, types.NewIDV7Random(), wsID)
		m.projects.On("MyProjects",
			mock.Anything,
			userID,
			wsID,
		).Return([]projectsPkg.MyProject{{Project: p, Favorite: true, ActiveAt: activeAt}}, nil).Once()

		in := projects.GetMyInput{
			WorkspaceID: wsID,
			User:        testhelpers.GetTestUser(t, userID)}

		resp, err := r.HandleGetMy(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(projects.MyProjectsOutput)
		require.True(t, ok)
		require.Len(t, out.List, 1)
		assert.Equal(t, p.ID(), out.List[0].ID)
		assert.True(t, out.List[0].Favorite)
		assert.Equal(t, activeAt, out.List[0].ActiveAt)
	})

	t.Run("empty result", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("MyProjects",
			mock.Anything,
			userID,
			wsID,
		).Return([]projectsPkg.MyProject{}, nil).Once()

		in := projects.GetMyInput{
			WorkspaceID: wsID,
			User:        testhelpers.GetTestUser(t, userID)}

		resp, err := r.HandleGetMy(t.Context(), in)
		require.NoError(t, err)
		out, ok := resp.Response.(projects.MyProjectsOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("domain error bubbles wrapped", func(t *testing.T) {
		r, m := getInstance(t)

		m.projects.On("MyProjects",
			mock.Anything, userID, wsID,
		).Return(nil, assert.AnError).Once()

		in := projects.GetMyInput{
			WorkspaceID: wsID,
			User:        testhelpers.GetTestUser(t, userID)}

		_, err := r.HandleGetMy(t.Context(), in)
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to list user projects")
	})
}
