package cachestore_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/testhelpers"
)

func TestStore_Metrics(t *testing.T) {
	t.Run("get counts hits and misses", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("hit-key").SetVal(`"hello"`)
		mock.ExpectGet("miss-key").RedisNil()

		hit := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "get", "result", "hit")
		miss := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "get", "result", "miss")
		timed := testhelpers.WatchMetric(t, "bp_cachestore_ops_duration_seconds", "op", "get")
		var dest string
		require.NoError(t, i.Get(t.Context(), "hit-key", &dest))
		require.Error(t, i.Get(t.Context(), "miss-key", &dest))
		hit(1)
		miss(1)
		timed(2)
	})

	t.Run("set, delete and errors", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectSet("k", `"v"`, time.Minute).SetVal("OK")
		mock.ExpectSet("k", `"v"`, time.Minute).SetErr(assert.AnError)
		mock.ExpectDel("k").SetVal(1)

		ok := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "set", "result", "ok")
		failed := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "set", "result", "error")
		deleted := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "delete", "result", "ok")
		require.NoError(t, i.Set(t.Context(), "k", "v", time.Minute))
		require.Error(t, i.Set(t.Context(), "k", "v", time.Minute))
		i.Delete(t.Context(), "k")
		ok(1)
		failed(1)
		deleted(1)
	})

	t.Run("offline operations are not counted", func(t *testing.T) {
		i, _ := getInstance(t, false)

		set := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "set", "result", "ok")
		require.NoError(t, i.Set(t.Context(), "k", "v", time.Minute))
		set(0)
	})

	t.Run("once counts a miss then a hit", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("once-key").RedisNil()
		mock.ExpectSet("once-key", `"computed"`, time.Minute).SetVal("OK")
		mock.ExpectGet("once-key").SetVal(`"computed"`)

		miss := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "once", "result", "miss")
		hit := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "once", "result", "hit")
		set := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "set", "result", "ok")
		var dest string
		fn := func(_ context.Context) (any, error) { return "computed", nil }
		require.NoError(t, i.Once(t.Context(), "once-key", &dest, time.Minute, fn))
		require.NoError(t, i.Once(t.Context(), "once-key", &dest, time.Minute, fn))
		miss(1)
		hit(1)
		set(1)
	})

	t.Run("once does not count what its loader does", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("failing-key").RedisNil()

		miss := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "once", "result", "miss")
		failed := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "once", "result", "error")
		var dest string
		err := i.Once(t.Context(), "failing-key", &dest, time.Minute, func(context.Context) (any, error) {
			return nil, assert.AnError
		})
		require.ErrorIs(t, err, assert.AnError)
		miss(1)
		failed(0)
	})

	t.Run("once counts Redis failing as an error", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("broken-key").SetErr(assert.AnError)
		mock.ExpectSet("broken-key", `"computed"`, time.Minute).SetVal("OK")

		failed := testhelpers.WatchMetric(t, "bp_cachestore_ops_total", "op", "once", "result", "error")
		var dest string
		require.NoError(t, i.Once(t.Context(), "broken-key", &dest, time.Minute, func(context.Context) (any, error) {
			return "computed", nil
		}))
		failed(1)
	})

	t.Run("up follows the online status", func(t *testing.T) {
		i, _ := getInstance(t, true)
		assert.InDelta(t, 1, testhelpers.MetricValue(t, "bp_cachestore_ops_up", nil), 0)
		i.SetOnline(false)
		assert.InDelta(t, 0, testhelpers.MetricValue(t, "bp_cachestore_ops_up", nil), 0)
	})
}
