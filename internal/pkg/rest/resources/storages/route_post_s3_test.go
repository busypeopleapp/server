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
	"busypeople.tech/server/internal/pkg/storage/storer"
)

func Test_Resource_HandlePostS3(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		s := mockStorage(t)
		settings := storer.S3Settings{
			Bucket:    "b",
			Endpoint:  "https://s3.example",
			AccessKey: "AK",
			SecretKey: "SK",
		}

		m.storage.On("CreateS3", mock.Anything, "backup", settings).
			Return(s, nil).Once()

		resp, err := r.HandlePostS3(t.Context(), storages.PostS3Input{
			Name:     "backup",
			Settings: settings,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)
	})

	t.Run("name conflict bubbles 409", func(t *testing.T) {
		r, m := getInstance(t)

		m.storage.On("CreateS3", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, storagePkg.ErrNameAlreadyUsed).Once()

		_, err := r.HandlePostS3(t.Context(), storages.PostS3Input{
			Name:     "taken",
			Settings: storer.S3Settings{Bucket: "b"},
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.Conflict, restErr.Type)
	})

	t.Run("invalid name bubbles 422 InvalidRequest", func(t *testing.T) {
		r, m := getInstance(t)

		m.storage.On("CreateS3", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, storagePkg.ErrNameInvalid).Once()

		_, err := r.HandlePostS3(t.Context(), storages.PostS3Input{
			Name:     "",
			Settings: storer.S3Settings{Bucket: "b"},
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("server error", func(t *testing.T) {
		r, m := getInstance(t)

		m.storage.On("CreateS3", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, assert.AnError).Once()

		_, err := r.HandlePostS3(t.Context(), storages.PostS3Input{
			Name:     "boom",
			Settings: storer.S3Settings{Bucket: "b"},
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to create s3 storage")
	})
}
