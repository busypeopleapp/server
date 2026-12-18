package workspaces_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/testhelpers"
)

func Test_Resource_HandlePostRestore(t *testing.T) {
	t.Run("returns the restored workspace", func(t *testing.T) {
		r, m := getInstance(t)
		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("IsManaged", mock.Anything, ws.ID()).Return(false, nil).Once()
		m.ws.On("Restore", mock.Anything, ws.ID(), mock.Anything).Return(ws, nil).Once()

		resp, err := r.HandlePostRestore(t.Context(), workspaces.AdminWorkspaceInput{ID: ws.ID()})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
		out, ok := resp.Response.(workspaces.WorkspaceOutput)
		require.True(t, ok)
		assert.Equal(t, ws.ID(), out.ID)
		assert.Nil(t, out.DeletedAt)
	})

	for _, tc := range []struct {
		name string
		err  error
		typ  resterrors.ErrorType
	}{
		{"an unknown or purged workspace is 404", wsPkg.ErrNoSuchWorkspace, resterrors.NotFound},
		{"a workspace due for the purge is 409", wsPkg.ErrRestoreTooLate, resterrors.Conflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, m := getInstance(t)
			ws := testhelpers.GetTestWorkspace(t)

			m.ws.On("IsManaged", mock.Anything, ws.ID()).Return(false, nil).Once()
			m.ws.On("Restore", mock.Anything, ws.ID(), mock.Anything).Return(nil, tc.err).Once()

			_, err := r.HandlePostRestore(t.Context(), workspaces.AdminWorkspaceInput{ID: ws.ID()})
			var restErr *resterrors.Error
			require.ErrorAs(t, err, &restErr)
			assert.Equal(t, tc.typ, restErr.Type)
		})
	}
}
