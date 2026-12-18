package storages_test

import (
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/storages"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
	storagePkg "busypeople.tech/server/internal/pkg/storage"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/pkg/types"
)

func Test_Resource_HandlePostAzureBlob(t *testing.T) {
	settings := storer.AzureBlobSettings{
		AccountURL: "http://127.0.0.1:10000/devstoreaccount1",
		Container:  "files",
		AccountKey: "hush",
	}

	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		s := storagePkg.FromDB(&repository.Storage{
			ID:   types.NewIDV7Random(),
			Name: "blobs",
			Type: repository.StorageTypeAzblob,
			Settings: []byte(
				`{"account_url":"http://127.0.0.1:10000/devstoreaccount1","container":"files","account_key":"hush"}`,
			),
			CreatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
			UpdatedAt: time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC),
		})
		m.storage.On("CreateAzureBlob", mock.Anything, "blobs", settings).
			Return(s, nil).Once()

		resp, err := r.HandlePostAzureBlob(t.Context(), storages.PostAzureBlobInput{
			Name:     "blobs",
			Settings: settings,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(storages.StorageOutput)
		require.True(t, ok)
		assert.Equal(t, repository.StorageTypeAzblob, out.Type)
		assert.NotContains(t, out.Settings, "hush", "account_key is redacted")
		assert.JSONEq(t,
			`{"account_url":"http://127.0.0.1:10000/devstoreaccount1","container":"files"}`,
			out.Settings)
	})

	t.Run("name conflict bubbles 409", func(t *testing.T) {
		r, m := getInstance(t)

		m.storage.On("CreateAzureBlob", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, storagePkg.ErrNameAlreadyUsed).Once()

		_, err := r.HandlePostAzureBlob(t.Context(), storages.PostAzureBlobInput{
			Name:     "taken",
			Settings: settings,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("invalid name bubbles 422 InvalidRequest", func(t *testing.T) {
		r, m := getInstance(t)

		m.storage.On("CreateAzureBlob", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, storagePkg.ErrNameInvalid).Once()

		_, err := r.HandlePostAzureBlob(t.Context(), storages.PostAzureBlobInput{
			Name:     "",
			Settings: settings,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("server error", func(t *testing.T) {
		r, m := getInstance(t)

		m.storage.On("CreateAzureBlob", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, assert.AnError).Once()

		_, err := r.HandlePostAzureBlob(t.Context(), storages.PostAzureBlobInput{
			Name:     "boom",
			Settings: settings,
		})
		require.ErrorIs(t, err, assert.AnError)
		require.ErrorContains(t, err, "failed to create azblob storage")
	})
}
