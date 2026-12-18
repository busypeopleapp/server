package storer_test

import (
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
)

// storageRow builds a *repository.Storage suitable for storer.New.
// settings may be:
//   - nil           → leaves the JSONB column empty (mirrors a fresh row).
//   - []byte        → used as-is (lets a test inject malformed JSON).
//   - any other map → marshalled to JSON.
func storageRow(t *testing.T, name string, typ repository.StorageType, settings any) *repository.Storage {
	t.Helper()
	var raw []byte
	switch s := settings.(type) {
	case nil:
	case []byte:
		raw = s
	default:
		var err error
		raw, err = json.Marshal(s)
		require.NoError(t, err)
	}
	return &repository.Storage{
		Name:     name,
		Type:     typ,
		Settings: raw,
	}
}

func TestNew_Local(t *testing.T) {
	row := storageRow(t, "primary", repository.StorageTypeLocal, map[string]any{
		"root_path": t.TempDir(),
	})

	d, err := storer.New(t.Context(), row)
	require.NoError(t, err)
	require.NotNil(t, d)

	// Round-trip a payload to confirm New returned a working Driver, not
	// just a non-nil value of the right interface type.
	require.NoError(t, d.Put(t.Context(), "k", strings.NewReader("v")))
	rc, err := d.Get(t.Context(), "k")
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })

	got, err := io.ReadAll(rc)
	require.NoError(t, err)
	assert.Equal(t, "v", string(got))
}

func TestNew_S3(t *testing.T) {
	srv := newFakeS3(t)
	row := storageRow(t, "primary", repository.StorageTypeS3, map[string]any{
		"bucket":         testBucket,
		"endpoint":       srv.URL,
		"region":         "us-east-1",
		"access_key":     "AKIATEST",
		"secret_key":     "secret",
		"use_path_style": true,
	})

	d, err := storer.New(t.Context(), row)
	require.NoError(t, err)
	require.NotNil(t, d)

	// Round-trip via the fake server for the same reason as the local case.
	require.NoError(t, d.Put(t.Context(), "k", strings.NewReader("v")))
	rc, err := d.Get(t.Context(), "k")
	require.NoError(t, err)
	t.Cleanup(func() { _ = rc.Close() })

	got, err := io.ReadAll(rc)
	require.NoError(t, err)
	assert.Equal(t, "v", string(got))
}

func TestNew_UnknownType(t *testing.T) {
	row := &repository.Storage{
		Name: "weird",
		Type: repository.StorageType("nope"),
	}
	_, err := storer.New(t.Context(), row)
	require.Error(t, err)
	assert.Contains(t, err.Error(), `unknown storage type "nope"`)
	assert.Contains(t, err.Error(), `"weird"`,
		"error should name the storage so operators can find it")
}

func TestNew_InvalidSettingsJSON(t *testing.T) {
	row := storageRow(t, "broken", repository.StorageTypeLocal, []byte("{not json"))
	_, err := storer.New(t.Context(), row)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "decode settings")
	assert.Contains(t, err.Error(), `"broken"`)
}

func TestNew_NilSettingsHitRequiredFieldCheck(t *testing.T) {
	// A row with empty Settings is a legal DB state (NULL or empty bytes).
	// The dispatcher forwards the bytes verbatim; the per-driver parser
	// skips the JSON unmarshal when the slice is empty and runs on a
	// zero-valued struct, so the required-field check ("root_path is
	// required") is what surfaces. This locks in: empty-settings is a
	// validation error, not a nil-pointer panic.
	row := storageRow(t, "empty", repository.StorageTypeLocal, nil)
	_, err := storer.New(t.Context(), row)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "root_path is required")
}

func TestNew_BubblesDriverSettingsError(t *testing.T) {
	// S3 with an empty settings map: the dispatch succeeds but NewS3's
	// parser rejects the missing bucket. We should see that exact error,
	// not a wrapped "dispatch failed" or similar generic message.
	row := storageRow(t, "no-bucket", repository.StorageTypeS3, map[string]any{})
	_, err := storer.New(t.Context(), row)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "bucket is required")
}
