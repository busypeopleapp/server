package workspaces_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMock "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Resource_HandlePatchID(t *testing.T) {
	t.Run("happy path update name", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()

		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{
			Name: new("New Name"),
		}).Return(ws, nil).Once()

		resp, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:   ws.ID(),
			Name: "New Name",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspaceOutput)
		require.True(t, ok)
		assert.Equal(t, ws.ID(), out.ID)
	})

	t.Run("an instance admin sets the state", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).Return(ws, nil).Once()
		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{
			State: new(repository.WorkspaceStateLocked),
		}).Return(ws, nil).Once()

		resp, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{ID: ws.ID(), State: "locked"})
		require.NoError(t, err)
		out, ok := resp.Response.(workspaces.WorkspaceOutput)
		require.True(t, ok)
		assert.Equal(t, "active", out.State, "the output is the updated workspace's")
	})

	t.Run("happy path update slug", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()
		m.ws.On("GetBySlug", t.Context(), "new-slug", mock.Anything).
			Return(nil, wsPkg.ErrNoSuchWorkspace).Once()

		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{
			Slug: new("new-slug"),
		}).Return(ws, nil).Once()

		resp, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:   ws.ID(),
			Slug: "new-slug",
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	for _, tc := range []struct {
		name string
		err  error
		typ  resterrors.ErrorType
	}{
		{"an invalid slug rejected by the domain is 422", wsPkg.ErrInvalidSlug, resterrors.InvalidRequest},
		{"a slug taken meanwhile is 409", wsPkg.ErrUsedSlug, resterrors.Conflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m := getInstance(t)
			ws := testhelpers.GetTestWorkspace(t)

			m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).Return(ws, nil).Once()
			m.ws.On("GetBySlug", t.Context(), "bad--slug", mock.Anything).Return(nil, wsPkg.ErrNoSuchWorkspace).Once()
			m.ws.On("Update", t.Context(), ws.ID(), mock.Anything).Return(nil, tc.err).Once()

			_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{ID: ws.ID(), Slug: "bad--slug"})
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.typ, restErr.Type)
		})
	}

	t.Run("workspace not found", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(nil, wsPkg.ErrNoSuchWorkspace).Once()

		_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:   ws.ID(),
			Name: "New Name",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("get workspace unexpected error", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(nil, assert.AnError).Once()

		_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:   ws.ID(),
			Name: "New Name",
		})
		require.Error(t, err)
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("slug already taken", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		existingWs := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()
		m.ws.On("GetBySlug", t.Context(), "taken-slug", mock.Anything).
			Return(existingWs, nil).Once()

		_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:   ws.ID(),
			Slug: "taken-slug",
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("slug check unexpected error", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()
		m.ws.On("GetBySlug", t.Context(), "new-slug", mock.Anything).
			Return(nil, assert.AnError).Once()

		_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:   ws.ID(),
			Slug: "new-slug",
		})
		require.Error(t, err)
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("happy path update description", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()

		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{
			Description: new("New description"),
		}).Return(ws, nil).Once()

		resp, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:          ws.ID(),
			Description: new("New description"),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("an empty description clears it", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).Return(ws, nil).Once()
		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{Description: new("")}).Return(ws, nil).Once()

		_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{ID: ws.ID(), Description: new("")})
		require.NoError(t, err)
	})

	t.Run("happy path set quota", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		planID := types.NewIDV7Random()

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()

		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{
			Plan: types.NewNullIDV7FromIDV7(&planID),
		}).Return(ws, nil).Once()

		resp, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:   ws.ID(),
			Plan: types.NewNullIDV7FromIDV7(&planID),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("happy path remove quota", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()

		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{
			RemovePlan: true,
		}).Return(ws, nil).Once()

		resp, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:         ws.ID(),
			RemovePlan: true,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("update error", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()

		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{
			Name: new("New Name"),
		}).Return(nil, assert.AnError).Once()

		_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:   ws.ID(),
			Name: "New Name",
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to update workspace")
	})

	t.Run("forwards storage assignment to Update", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		storageID := types.NewIDV7Random()
		storage := types.NewNullIDV7FromIDV7(&storageID)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()
		m.ws.On("Update", t.Context(), ws.ID(), wsPkg.UpdateParams{
			Storage: storage,
		}).Return(ws, nil).Once()

		resp, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:      ws.ID(),
			Storage: storage,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("invalid storage bubbles 422 with field error", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		storageID := types.NewIDV7Random()
		storage := types.NewNullIDV7FromIDV7(&storageID)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()
		m.ws.On("Update", t.Context(), ws.ID(), mock.Anything).
			Return(nil, wsPkg.ErrInvalidStorage).Once()

		_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:      ws.ID(),
			Storage: storage,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("storage already set bubbles 409 with field error", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		storageID := types.NewIDV7Random()
		storage := types.NewNullIDV7FromIDV7(&storageID)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()
		m.ws.On("Update", t.Context(), ws.ID(), mock.Anything).
			Return(nil, wsPkg.ErrStorageAlreadySet).Once()

		_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{
			ID:      ws.ID(),
			Storage: storage,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})
}

func Test_Resource_HandlePatchID_managed(t *testing.T) {
	r, m := getInstance(t)
	id := types.NewIDV7Random()
	ws := wsMock.NewWorkspace(t)
	ws.On("ExternalID").Return(new("acme")).Once()
	m.ws.On("Get", t.Context(), id, mock.Anything).Return(ws, nil).Once()

	_, err := r.HandlePatchID(t.Context(), workspaces.PatchIDInput{ID: id, Name: "New Name"})
	var restErr *resterrors.Error
	require.ErrorAs(t, err, &restErr)
	assert.Equal(t, resterrors.SaaSManaged, restErr.Type)
}
