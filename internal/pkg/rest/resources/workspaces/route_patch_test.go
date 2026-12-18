package workspaces_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePatch(t *testing.T) {
	setup := func(t *testing.T) (*workspaces.Resources, *mocks, workspaces.PatchInput) {
		t.Helper()
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)
		in := workspaces.PatchInput{}
		in.Workspace, in.WorkspaceID = ws, ws.ID()
		in.Session.User = types.NewIDV7Random()
		return r, m, in
	}

	t.Run("changes the name and clears the description", func(t *testing.T) {
		r, m, in := setup(t)
		in.Name, in.Description = new("  New name "), new("")
		m.ws.On("Update", mock.Anything, in.WorkspaceID, mock.MatchedBy(func(p wsPkg.UpdateParams) bool {
			return *p.Name == "New name" && *p.Description == "" && *p.Admin == in.Session.User &&
				p.Slug == nil && !p.Plan.Valid && !p.RemovePlan && !p.Storage.Valid
		})).Return(in.Workspace, nil).Once()

		resp, err := r.HandlePatch(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("a blank name is refused", func(t *testing.T) {
		r, _, in := setup(t)
		in.Name = new("   ")

		_, err := r.HandlePatch(t.Context(), in)
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
		assert.Contains(t, restErr.Fields, "name")
	})

	t.Run("nothing to change returns the workspace", func(t *testing.T) {
		r, _, in := setup(t)

		resp, err := r.HandlePatch(t.Context(), in)
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("error", func(t *testing.T) {
		r, m, in := setup(t)
		in.Description = new("About us")
		m.ws.On("Update", mock.Anything, in.WorkspaceID, mock.Anything).Return(nil, errors.New("db error")).Once()

		_, err := r.HandlePatch(t.Context(), in)
		require.ErrorContains(t, err, "failed to update workspace")
	})
}
