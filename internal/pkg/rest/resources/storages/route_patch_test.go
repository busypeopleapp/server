package storages_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/storages"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	storagePkg "busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandlePatch(t *testing.T) {
	t.Run("happy path forwards name + settings", func(t *testing.T) {
		r, m := getInstance(t)

		s := mockStorage(t)
		id := s.ID()
		newName := "renamed"
		newSettings := []byte(`{"root_path":"/data"}`)

		m.storage.On(
			"Update",
			mock.Anything,
			id,
			storagePkg.UpdateParams{Name: &newName, Settings: newSettings},
		).Return(s, nil).Once()

		resp, err := r.HandlePatch(t.Context(), storages.PatchInput{
			ID:       id,
			Name:     &newName,
			Settings: newSettings,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)
	})

	t.Run("double-encoded settings string is unwrapped before forwarding", func(t *testing.T) {
		r, m := getInstance(t)

		s := mockStorage(t)
		id := s.ID()
		raw := []byte(`"{\"root_path\":\"/data\"}"`)
		expectedInner := []byte(`{"root_path":"/data"}`)

		m.storage.On(
			"Update",
			mock.Anything,
			id,
			storagePkg.UpdateParams{Settings: expectedInner},
		).Return(s, nil).Once()

		_, err := r.HandlePatch(t.Context(), storages.PatchInput{
			ID:       id,
			Settings: raw,
		})
		require.NoError(t, err)
	})

	t.Run("not found bubbles 404", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("Update", mock.Anything, id, mock.Anything).
			Return(nil, storagePkg.ErrNoSuchStorage).Once()

		_, err := r.HandlePatch(t.Context(), storages.PatchInput{ID: id})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("name conflict bubbles 409", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("Update", mock.Anything, id, mock.Anything).
			Return(nil, storagePkg.ErrNameAlreadyUsed).Once()

		_, err := r.HandlePatch(t.Context(), storages.PatchInput{ID: id})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("invalid name bubbles 422 InvalidRequest", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("Update", mock.Anything, id, mock.Anything).
			Return(nil, storagePkg.ErrNameInvalid).Once()

		_, err := r.HandlePatch(t.Context(), storages.PatchInput{ID: id})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("server error", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("Update", mock.Anything, id, mock.Anything).
			Return(nil, assert.AnError).Once()

		_, err := r.HandlePatch(t.Context(), storages.PatchInput{ID: id})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to update storage")
	})
}
