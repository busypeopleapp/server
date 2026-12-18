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

func Test_Resource_HandlePostLocal(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		r, m := getInstance(t)

		s := mockStorage(t)
		settings := storer.LocalSettings{RootPath: "/srv/store"}

		m.storage.On("CreateLocal", mock.Anything, "primary", settings).
			Return(s, nil).Once()

		resp, err := r.HandlePostLocal(t.Context(), storages.PostLocalInput{
			Name:     "primary",
			Settings: settings,
		})
		require.NoError(t, err)
		assert.Equal(t, http.StatusCreated, resp.StatusCode)

		out, ok := resp.Response.(storages.StorageOutput)
		require.True(t, ok)
		assert.Equal(t, "primary", out.Name)
	})

	t.Run("name conflict bubbles 409", func(t *testing.T) {
		r, m := getInstance(t)

		settings := storer.LocalSettings{RootPath: "/srv/store"}
		m.storage.On("CreateLocal", mock.Anything, "taken", settings).
			Return(nil, storagePkg.ErrNameAlreadyUsed).Once()

		_, err := r.HandlePostLocal(t.Context(), storages.PostLocalInput{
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

		settings := storer.LocalSettings{RootPath: "/srv/store"}
		m.storage.On("CreateLocal", mock.Anything, "  ", settings).
			Return(nil, storagePkg.ErrNameInvalid).Once()

		_, err := r.HandlePostLocal(t.Context(), storages.PostLocalInput{
			Name:     "  ",
			Settings: settings,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})

	t.Run("server error", func(t *testing.T) {
		r, m := getInstance(t)

		m.storage.On("CreateLocal", mock.Anything, mock.Anything, mock.Anything).
			Return(nil, assert.AnError).Once()

		_, err := r.HandlePostLocal(t.Context(), storages.PostLocalInput{
			Name:     "boom",
			Settings: storer.LocalSettings{RootPath: "/srv/store"},
		})
		require.Error(t, err)
		require.ErrorContains(t, err, "failed to create local storage")
	})
}
