package storer_test

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/db/repository"
	"busypeople.tech/server/internal/pkg/storage/storer"
	"busypeople.tech/server/testhelpers"
)

func TestInstrument(t *testing.T) {
	local, err := storer.NewLocal(t.Context(), storer.DriverConfig{
		Type:     repository.StorageTypeLocal,
		Settings: localSettings(t, t.TempDir()),
	})
	require.NoError(t, err)
	d := storer.Instrument(local, "local")

	put := testhelpers.WatchMetric(t, "bp_storage_ops_total", "backend", "local", "op", "put", "result", "ok")
	timed := testhelpers.WatchMetric(t, "bp_storage_ops_duration_seconds", "backend", "local", "op", "put")
	require.NoError(t, d.Put(t.Context(), "a/b.txt", strings.NewReader("hello")))
	put(1)
	timed(1)

	exists := testhelpers.WatchMetric(t, "bp_storage_ops_total", "backend", "local", "op", "exists", "result", "ok")
	ok, err := d.Exists(t.Context(), "a/b.txt")
	require.NoError(t, err)
	assert.True(t, ok)
	exists(1)

	get := testhelpers.WatchMetric(t, "bp_storage_ops_total", "backend", "local", "op", "get", "result", "ok")
	r, err := d.Get(t.Context(), "a/b.txt")
	require.NoError(t, err)
	require.NoError(t, r.Close())
	get(1)

	failed := testhelpers.WatchMetric(t, "bp_storage_ops_total", "backend", "local", "op", "get", "result", "error")
	_, err = d.Get(t.Context(), "nope.txt")
	require.Error(t, err)
	failed(1)

	deleted := testhelpers.WatchMetric(t, "bp_storage_ops_total", "backend", "local", "op", "delete", "result", "ok")
	require.NoError(t, d.Delete(t.Context(), "a/b.txt"))
	deleted(1)
}
