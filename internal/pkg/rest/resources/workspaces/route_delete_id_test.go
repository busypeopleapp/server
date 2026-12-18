package workspaces_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/workspaces"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	wsPkg "busypeople.tech/server/internal/pkg/workspaces"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleDeleteID(t *testing.T) {
	t.Run("deletes the workspace", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.ws.On("IsManaged", mock.Anything, id).Return(false, nil).Once()

		m.ws.On("Delete", mock.Anything, id, mock.Anything).Return(nil).Once()

		_, err := r.HandleDeleteID(t.Context(), workspaces.AdminWorkspaceInput{ID: id})
		require.NoError(t, err)
	})

	t.Run("an unknown workspace is 404", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.ws.On("IsManaged", mock.Anything, id).Return(false, nil).Once()

		m.ws.On("Delete", mock.Anything, id, mock.Anything).Return(wsPkg.ErrNoSuchWorkspace).Once()

		_, err := r.HandleDeleteID(t.Context(), workspaces.AdminWorkspaceInput{ID: id})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("another failure is returned", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.ws.On("IsManaged", mock.Anything, id).Return(false, nil).Once()

		m.ws.On("Delete", mock.Anything, id, mock.Anything).Return(assert.AnError).Once()

		_, err := r.HandleDeleteID(t.Context(), workspaces.AdminWorkspaceInput{ID: id})
		require.ErrorIs(t, err, assert.AnError)
	})
}

func Test_Resource_HandleDeleteID_managed(t *testing.T) {
	t.Run("a workspace the SaaS manages is refused", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.ws.On("IsManaged", mock.Anything, id).Return(true, nil).Once()

		_, err := r.HandleDeleteID(t.Context(), workspaces.AdminWorkspaceInput{ID: id})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.SaaSManaged, restErr.Type)
	})

	t.Run("nor restored", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.ws.On("IsManaged", mock.Anything, id).Return(true, nil).Once()

		_, err := r.HandlePostRestore(t.Context(), workspaces.AdminWorkspaceInput{ID: id})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.SaaSManaged, restErr.Type)
	})

	t.Run("an unknown workspace is 404", func(t *testing.T) {
		r, m := getInstance(t)
		id := types.NewIDV7Random()
		m.ws.On("IsManaged", mock.Anything, id).Return(false, wsPkg.ErrNoSuchWorkspace).Once()

		_, err := r.HandleDeleteID(t.Context(), workspaces.AdminWorkspaceInput{ID: id})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})
}
