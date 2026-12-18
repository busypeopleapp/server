package storages_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/rest/resources/storages"
	"busypeople.tech/server/internal/pkg/rest/resterrors"
)

func Test_Resource_HandlePostValidate(t *testing.T) {
	t.Run("happy path forwards type + raw settings", func(t *testing.T) {
		r, m := getInstance(t)

		raw := json.RawMessage(`{"root_path":"/tmp/x"}`)
		m.storage.On(
			"ValidateSettings",
			mock.Anything,
			repository.StorageTypeLocal,
			[]byte(raw),
		).Return(nil).Once()

		_, err := r.HandlePostValidate(t.Context(), storages.PostValidateInput{
			Type:     string(repository.StorageTypeLocal),
			Settings: raw,
		})
		require.NoError(t, err)
	})

	t.Run("double-encoded settings string is unwrapped before forwarding", func(t *testing.T) {
		// Mirrors the actual admin-UI quirk: settings arrives as a JSON
		// string. The handler must unwrap it once so the storage Handler
		// sees the inner object bytes, not `"{\"...\"}"`.
		r, m := getInstance(t)

		raw := json.RawMessage(`"{\"file_mode\":384,\"root_path\":\"/tmp/test\"}"`)
		expectedInner := []byte(`{"file_mode":384,"root_path":"/tmp/test"}`)

		m.storage.On(
			"ValidateSettings",
			mock.Anything,
			repository.StorageTypeLocal,
			expectedInner,
		).Return(nil).Once()

		_, err := r.HandlePostValidate(t.Context(), storages.PostValidateInput{
			Type:     string(repository.StorageTypeLocal),
			Settings: raw,
		})
		require.NoError(t, err)
	})

	t.Run("validation failure surfaces as 422 InvalidRequest", func(t *testing.T) {
		r, m := getInstance(t)

		raw := json.RawMessage(`{}`)
		m.storage.On(
			"ValidateSettings",
			mock.Anything,
			repository.StorageTypeS3,
			[]byte(raw),
		).Return(assert.AnError).Once()

		_, err := r.HandlePostValidate(t.Context(), storages.PostValidateInput{
			Type:     string(repository.StorageTypeS3),
			Settings: raw,
		})
		require.Error(t, err)

		var restErr *resterrors.Error
		require.ErrorAs(t, err, &restErr)
		assert.Equal(t, resterrors.InvalidRequest, restErr.Type)
	})
}
