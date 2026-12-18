package storages_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db"
	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/storages"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	storagePkg "busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/pkg/types"
)

func mockStorage(t *testing.T) *storagePkg.Storage {
	t.Helper()

	return storagePkg.FromDB(&repository.Storage{
		ID:        types.NewIDV7Random(),
		Name:      "primary",
		Type:      repository.StorageTypeLocal,
		IsDefault: false,
		UsedBytes: 0,
		Settings:  []byte(`{"root_path":"/tmp"}`),
		CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
	})
}

func Test_Resource_HandleGetByID(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		s := mockStorage(t)
		id := s.ID()

		m.storage.On("Get", mock.Anything, id).
			Return(s, nil).Once()

		resp, err := r.HandleGetByID(t.Context(), storages.GetInput{ID: id})
		require.NoError(t, err)
		assert.Equal(t, http.StatusOK, resp.StatusCode)

		out, ok := resp.Response.(storages.StorageOutput)
		require.True(t, ok)
		assert.Equal(t, id, out.ID)
		assert.Equal(t, "primary", out.Name)
		assert.Equal(t, repository.StorageTypeLocal, out.Type)
	})

	t.Run("redacts s3 secret_key", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		s := storagePkg.FromDB(&repository.Storage{
			ID:        id,
			Name:      "backup",
			Type:      repository.StorageTypeS3,
			IsDefault: false,
			UsedBytes: 0,
			Settings:  []byte(`{"bucket":"b","secret_key":"hush"}`),
			CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		})

		m.storage.On("Get", mock.Anything, id).
			Return(s, nil).Once()

		resp, err := r.HandleGetByID(t.Context(), storages.GetInput{ID: id})
		require.NoError(t, err)
		out, ok := resp.Response.(storages.StorageOutput)
		require.True(t, ok)
		assert.NotContains(t, out.Settings, "hush",
			"secret_key is redacted unless asked for")
	})

	t.Run("reveals s3 secret_key when sensitive", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		s := storagePkg.FromDB(&repository.Storage{
			ID:       id,
			Name:     "backup",
			Type:     repository.StorageTypeS3,
			Settings: []byte(`{"bucket":"b","secret_key":"hush"}`),
		})
		m.storage.On("Get", mock.Anything, id).Return(s, nil).Once()

		resp, err := r.HandleGetByID(t.Context(), storages.GetInput{ID: id, Sensitive: true})
		require.NoError(t, err)
		out, ok := resp.Response.(storages.StorageOutput)
		require.True(t, ok)
		assert.JSONEq(t, `{"bucket":"b","secret_key":"hush"}`, out.Settings)
	})

	t.Run("redacts azblob account_key", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		s := storagePkg.FromDB(&repository.Storage{
			ID:   id,
			Name: "blobs",
			Type: repository.StorageTypeAzblob,
			Settings: []byte(
				`{"account_url":"https://acme.blob.core.windows.net/","container":"c","account_key":"hush"}`,
			),
		})
		m.storage.On("Get", mock.Anything, id).Return(s, nil).Once()

		resp, err := r.HandleGetByID(t.Context(), storages.GetInput{ID: id})
		require.NoError(t, err)
		out, ok := resp.Response.(storages.StorageOutput)
		require.True(t, ok)
		assert.JSONEq(t, `{"account_url":"https://acme.blob.core.windows.net/","container":"c"}`, out.Settings,
			"account_key is redacted unless asked for")
	})

	t.Run("reveals azblob account_key when sensitive", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		s := storagePkg.FromDB(&repository.Storage{
			ID:   id,
			Name: "blobs",
			Type: repository.StorageTypeAzblob,
			Settings: []byte(
				`{"account_url":"https://acme.blob.core.windows.net/","container":"c","account_key":"hush"}`,
			),
		})
		m.storage.On("Get", mock.Anything, id).Return(s, nil).Once()

		resp, err := r.HandleGetByID(t.Context(), storages.GetInput{ID: id, Sensitive: true})
		require.NoError(t, err)
		out, ok := resp.Response.(storages.StorageOutput)
		require.True(t, ok)
		assert.JSONEq(t,
			`{"account_url":"https://acme.blob.core.windows.net/","container":"c","account_key":"hush"}`,
			out.Settings)
	})

	t.Run("not found", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("Get", mock.Anything, id).
			Return(nil, storagePkg.ErrNoSuchStorage).Once()

		_, err := r.HandleGetByID(t.Context(), storages.GetInput{ID: id})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.NotFound, restErr.Type)
	})

	t.Run("database error", func(t *testing.T) {
		r, m := getInstance(t)

		id := types.NewIDV7Random()
		m.storage.On("Get", mock.Anything, id).
			Return(nil, db.ErrDB).Once()

		_, err := r.HandleGetByID(t.Context(), storages.GetInput{ID: id})
		require.ErrorIs(t, err, db.ErrDB)
	})
}
