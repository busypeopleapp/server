package storage_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
)

func Test_Instance_ValidateSettings(t *testing.T) {
	t.Run("local: typed struct happy path", func(t *testing.T) {
		i, _ := getInstance(t)

		err := i.ValidateSettings(t.Context(), repository.StorageTypeLocal, storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.NoError(t, err)
	})

	t.Run("local: raw JSON bytes happy path", func(t *testing.T) {
		i, _ := getInstance(t)

		raw := []byte(`{"root_path":"` + t.TempDir() + `"}`)
		err := i.ValidateSettings(t.Context(), repository.StorageTypeLocal, raw)
		require.NoError(t, err)
	})

	t.Run("local: json.RawMessage happy path", func(t *testing.T) {
		i, _ := getInstance(t)

		raw := json.RawMessage(`{"root_path":"` + t.TempDir() + `"}`)
		err := i.ValidateSettings(t.Context(), repository.StorageTypeLocal, raw)
		require.NoError(t, err)
	})

	t.Run("local: string happy path", func(t *testing.T) {
		i, _ := getInstance(t)

		err := i.ValidateSettings(
			t.Context(),
			repository.StorageTypeLocal,
			`{"root_path":"`+t.TempDir()+`"}`,
		)
		require.NoError(t, err)
	})

	t.Run("local: missing root_path is rejected", func(t *testing.T) {
		i, _ := getInstance(t)

		err := i.ValidateSettings(t.Context(), repository.StorageTypeLocal, storer.LocalSettings{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid configuration")
		assert.Contains(t, err.Error(), "root_path is required")
	})

	t.Run("nil settings hits required-field check", func(t *testing.T) {
		i, _ := getInstance(t)

		err := i.ValidateSettings(t.Context(), repository.StorageTypeLocal, nil)
		require.Error(t, err)
		assert.Contains(t, err.Error(), "root_path is required")
	})

	t.Run("malformed JSON bytes are rejected", func(t *testing.T) {
		i, _ := getInstance(t)

		err := i.ValidateSettings(t.Context(), repository.StorageTypeLocal, []byte("{not json"))
		require.Error(t, err)
		assert.Contains(t, err.Error(), "decode settings")
	})

	t.Run("unknown storage type is rejected", func(t *testing.T) {
		i, _ := getInstance(t)

		err := i.ValidateSettings(t.Context(), repository.StorageType("nope"), storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "unknown storage type")
	})

	t.Run("s3: missing bucket bubbles required-field error", func(t *testing.T) {
		// We can't reach the S3 startup probe without a live endpoint, but
		// we can check that the dispatcher and parser layers report a
		// missing bucket as "invalid configuration".
		i, _ := getInstance(t)

		err := i.ValidateSettings(t.Context(), repository.StorageTypeS3, storer.S3Settings{})
		require.Error(t, err)
		assert.Contains(t, err.Error(), "invalid configuration")
		assert.Contains(t, err.Error(), "bucket is required")
	})

	t.Run("does not touch the database", func(t *testing.T) {
		// The mocks fail the test if any unmatched DB query runs, so the
		// fact that we don't ExpectQuery anything here is the assertion.
		i, _ := getInstance(t)

		err := i.ValidateSettings(t.Context(), repository.StorageTypeLocal, storer.LocalSettings{
			RootPath: t.TempDir(),
		})
		require.NoError(t, err)
	})
}
