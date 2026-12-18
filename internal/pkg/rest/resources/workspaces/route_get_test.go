package workspaces_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandleGet(t *testing.T) {
	t.Run("happy path no filters", func(t *testing.T) {
		r, m := getInstance(t)

		ws1 := testhelpers.GetTestWorkspace(t)
		ws2 := testhelpers.GetTestWorkspace(t)

		m.ws.On("List", mock.Anything, wsPkg.ListParams{}, mock.Anything).
			Return([]wsPkg.Workspace{ws1, ws2}, int64(2), nil).Once()

		resp, err := r.HandleGet(t.Context(), workspaces.GetInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspacesOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 2)
	})

	t.Run("happy path with name filter", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		name := "Test"

		m.ws.On("List", mock.Anything, wsPkg.ListParams{Name: &name}, mock.Anything).
			Return([]wsPkg.Workspace{ws}, int64(1), nil).Once()

		resp, err := r.HandleGet(t.Context(), workspaces.GetInput{
			Name: "Test",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspacesOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
	})

	t.Run("happy path with deleted filter", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("List", mock.Anything, wsPkg.ListParams{Deleted: new(true)}, mock.Anything).
			Return([]wsPkg.Workspace{ws}, int64(1), nil).Once()

		resp, err := r.HandleGet(t.Context(), workspaces.GetInput{
			Deleted: new(true),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspacesOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
	})

	t.Run("happy path with slug filter", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		slug := "test-slug"

		m.ws.On("List", mock.Anything, wsPkg.ListParams{Slug: &slug}, mock.Anything).
			Return([]wsPkg.Workspace{ws}, int64(1), nil).Once()

		resp, err := r.HandleGet(t.Context(), workspaces.GetInput{
			Slug: "test-slug",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspacesOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
	})

	t.Run("empty result", func(t *testing.T) {
		r, m := getInstance(t)

		m.ws.On("List", mock.Anything, wsPkg.ListParams{}, mock.Anything).
			Return([]wsPkg.Workspace{}, int64(0), nil).Once()

		resp, err := r.HandleGet(t.Context(), workspaces.GetInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspacesOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		m.ws.On("List", mock.Anything, wsPkg.ListParams{}, mock.Anything).
			Return(nil, int64(0), db.ErrDB).Once()

		_, err := r.HandleGet(t.Context(), workspaces.GetInput{})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to search workspaces")
	})
}
