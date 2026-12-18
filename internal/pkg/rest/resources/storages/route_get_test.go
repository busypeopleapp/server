package storages_test

import (
	"net/http"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/storages"
	storagePkg "busypeople.tech/server/internal/pkg/storage"
)

func Test_Resource_HandleGet(t *testing.T) {
	t.Run("happy path no filters", func(t *testing.T) {
		r, m := getInstance(t)

		s1 := mockStorage(t)
		s2 := mockStorage(t)

		m.storage.On("List", mock.Anything, storagePkg.ListParams{}).
			Return([]*storagePkg.Storage{s1, s2}, int64(2), nil).Once()

		resp, err := r.HandleGet(t.Context(), storages.ListInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(storages.StoragesOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 2)
	})

	t.Run("forwards name + type + order_desc filters", func(t *testing.T) {
		r, m := getInstance(t)

		s := mockStorage(t)
		name := "primary"
		typ := repository.StorageTypeS3

		m.storage.On(
			"List",
			mock.Anything,
			storagePkg.ListParams{
				Name:      &name,
				Type:      &typ,
				Order:     storagePkg.OrderName,
				OrderDesc: true,
			},
		).Return([]*storagePkg.Storage{s}, int64(1), nil).Once()

		resp, err := r.HandleGet(t.Context(), storages.ListInput{
			Name:      "primary",
			Type:      string(repository.StorageTypeS3),
			Order:     string(storagePkg.OrderName),
			OrderDesc: true,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(storages.StoragesOutput)
		require.True(t, ok)
		assert.Len(t, out.List, 1)
	})

	t.Run("empty result", func(t *testing.T) {
		r, m := getInstance(t)

		m.storage.On("List", mock.Anything, storagePkg.ListParams{}).
			Return([]*storagePkg.Storage{}, int64(0), nil).Once()

		resp, err := r.HandleGet(t.Context(), storages.ListInput{})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(storages.StoragesOutput)
		require.True(t, ok)
		assert.Empty(t, out.List)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		m.storage.On("List", mock.Anything, storagePkg.ListParams{}).
			Return(nil, int64(0), db.ErrDB).Once()

		_, err := r.HandleGet(t.Context(), storages.ListInput{})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to list storages")
	})
}
