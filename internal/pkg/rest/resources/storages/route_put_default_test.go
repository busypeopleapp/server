package storages_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/rest/resources/storages"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	storagePkg "busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandlePutDefault(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("SetDefault", mock.Anything, id).Return(nil).Once()

		_, err := r.HandlePutDefault(t.Context(), storages.PutDefaultInput{ID: id})
		require.NoError(t, err)
	})

	t.Run("not found bubbles 404", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("SetDefault", mock.Anything, id).
			Return(storagePkg.ErrNoSuchStorage).Once()

		_, err := r.HandlePutDefault(t.Context(), storages.PutDefaultInput{ID: id})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("server error", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("SetDefault", mock.Anything, id).
			Return(assert.AnError).Once()

		_, err := r.HandlePutDefault(t.Context(), storages.PutDefaultInput{ID: id})
		require.Error(t, err)
		assert.ErrorContains(t, err, "failed to set default storage")
	})
}
