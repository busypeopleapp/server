package storages_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/rest/resources/storages"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	storagePkg "busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandleDelete(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("Delete", mock.Anything, id).Return(nil).Once()

		_, err := r.HandleDelete(t.Context(), storages.DeleteInput{ID: id})
		require.NoError(t, err)
	})

	t.Run("storage in use", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("Delete", mock.Anything, id).Return(storagePkg.ErrStorageInUse).Once()

		_, err := r.HandleDelete(t.Context(), storages.DeleteInput{ID: id})
		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
		assert.Equal(t, []string{"This storage is in use: workspaces or files are still on it."}, restErr.Details)
	})

	t.Run("server error", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("Delete", mock.Anything, id).Return(db.ErrDB).Once()

		_, err := r.HandleDelete(t.Context(), storages.DeleteInput{ID: id})
		require.Error(t, err)
		assert.ErrorContains(t, err, "failed to delete storage")
	})
}
