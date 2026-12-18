package workspaces_test

import (
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
	"busypeople.tech/server/testhelpers"
	wsMocks "busypeople.tech/server/testhelpers/mocks/internals/workspaces"
)

func Test_Resource_HandleGetByID(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(ws, nil).Once()

		resp, err := r.HandleGetByID(t.Context(), workspaces.GetByIDInput{
			ID: ws.ID(),
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspaceOutput)
		require.True(t, ok)
		assert.Equal(t, ws.ID(), out.ID)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(nil, wsPkg.ErrNoSuchWorkspace).Once()

		_, err := r.HandleGetByID(t.Context(), workspaces.GetByIDInput{
			ID: ws.ID(),
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("unexpected error", func(t *testing.T) {
		r, m := getInstance(t)

		ws := testhelpers.GetTestWorkspace(t)
		expectedErr := errors.New("database failure")

		m.ws.On("Get", t.Context(), ws.ID(), mock.Anything).
			Return(nil, expectedErr).Once()

		_, err := r.HandleGetByID(t.Context(), workspaces.GetByIDInput{
			ID: ws.ID(),
		})
		require.ErrorIs(t, err, expectedErr)
	})

	t.Run("url generation error logs warning", func(t *testing.T) {
		r, m := getInstance(t)

		wsID := types.NewIDV7Random()
		ws := wsMocks.NewWorkspace(t)
		ws.On("ID").Return(wsID).Maybe()
		ws.On("Name").Return("Test").Maybe()
		ws.On("Description").Return("").Maybe()
		ws.On("Slug").Return("test").Maybe()
		ws.On("Plan").Return(types.NullIDV7{}).Maybe()
		ws.On("Storage").Return(types.NullIDV7{}).Maybe()
		ws.On("DeletedAt").Return((*time.Time)(nil)).Maybe()
		ws.On("State").Return(repository.WorkspaceStateActive).Maybe()
		ws.On("ExternalID").Return((*string)(nil)).Maybe()
		ws.On("URL", mock.Anything).Return("", errors.New("url error")).Once()

		m.ws.On("Get", t.Context(), wsID, mock.Anything).
			Return(ws, nil).Once()

		resp, err := r.HandleGetByID(t.Context(), workspaces.GetByIDInput{
			ID: wsID,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(workspaces.WorkspaceOutput)
		require.True(t, ok)
		assert.Empty(t, out.URL)
	})
}
