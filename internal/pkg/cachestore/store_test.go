package cachestore_test

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
)

func TestStore_Set(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectSet("test-key", `"hello"`, time.Minute).SetVal("OK")

		err := i.Set(t.Context(), "test-key", "hello", time.Minute)
		require.NoError(t, err)
	})

	t.Run("offline returns nil", func(t *testing.T) {
		i, _ := getInstance(t, false)

		err := i.Set(t.Context(), "test-key", "hello", time.Minute)
		require.NoError(t, err)
	})

	t.Run("unmarshalable value", func(t *testing.T) {
		i, _ := getInstance(t, true)

		err := i.Set(t.Context(), "test-key", make(chan int), time.Minute)
		require.ErrorIs(t, err, cachestore.ErrInvalidValue)
	})

	t.Run("redis error", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectSet("test-key", `"hello"`, time.Minute).SetErr(assert.AnError)

		err := i.Set(t.Context(), "test-key", "hello", time.Minute)
		require.ErrorIs(t, err, cachestore.ErrRedisError)
	})
}

func TestStore_Get(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("test-key").SetVal(`"hello"`)

		var dest string
		err := i.Get(t.Context(), "test-key", &dest)
		require.NoError(t, err)
		assert.Equal(t, "hello", dest)
	})

	t.Run("offline returns ErrNoSuchKey", func(t *testing.T) {
		i, _ := getInstance(t, false)

		var dest string
		err := i.Get(t.Context(), "test-key", &dest)
		require.ErrorIs(t, err, cachestore.ErrNoSuchKey)
	})

	t.Run("key not found", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("test-key").RedisNil()

		var dest string
		err := i.Get(t.Context(), "test-key", &dest)
		require.ErrorIs(t, err, cachestore.ErrNoSuchKey)
	})

	t.Run("non-pointer dest", func(t *testing.T) {
		i, _ := getInstance(t, true)

		err := i.Get(t.Context(), "test-key", "not-a-pointer")
		require.ErrorIs(t, err, cachestore.ErrInvalidValue)
	})

	t.Run("redis error", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("test-key").SetErr(assert.AnError)

		var dest string
		err := i.Get(t.Context(), "test-key", &dest)
		require.ErrorIs(t, err, cachestore.ErrRedisError)
	})

	t.Run("invalid json", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("test-key").SetVal("not-json")

		var dest string
		err := i.Get(t.Context(), "test-key", &dest)
		require.ErrorIs(t, err, cachestore.ErrInvalidValue)
	})
}

func TestStore_Exists(t *testing.T) {
	t.Run("key exists", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectExists("test-key").SetVal(1)

		assert.True(t, i.Exists(t.Context(), "test-key"))
	})

	t.Run("key does not exist", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectExists("test-key").SetVal(0)

		assert.False(t, i.Exists(t.Context(), "test-key"))
	})

	t.Run("offline returns false", func(t *testing.T) {
		i, _ := getInstance(t, false)

		assert.False(t, i.Exists(t.Context(), "test-key"))
	})

	t.Run("redis error returns false", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectExists("test-key").SetErr(assert.AnError)

		assert.False(t, i.Exists(t.Context(), "test-key"))
	})
}

func TestStore_TTL(t *testing.T) {
	t.Run("returns TTL", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectTTL("test-key").SetVal(5 * time.Minute)

		got := i.TTL(t.Context(), "test-key")
		assert.Equal(t, 5*time.Minute, got)
	})

	t.Run("offline returns zero", func(t *testing.T) {
		i, _ := getInstance(t, false)

		got := i.TTL(t.Context(), "test-key")
		assert.Equal(t, time.Duration(0), got)
	})

	t.Run("redis error returns zero", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectTTL("test-key").SetErr(assert.AnError)

		got := i.TTL(t.Context(), "test-key")
		assert.Equal(t, time.Duration(0), got)
	})
}

func TestStore_Incr(t *testing.T) {
	t.Run("increments by 1 by default, by a custom delta otherwise", func(t *testing.T) {
		i, _ := getMemoryInstance(t)

		assert.Equal(t, int64(1), i.Incr(t.Context(), "test-key", time.Minute))
		assert.Equal(t, int64(6), i.Incr(t.Context(), "test-key", time.Minute, 5))
	})

	t.Run("the window is fixed: later increments never push the expiry back", func(t *testing.T) {
		i, mr := getMemoryInstance(t)

		// One increment every 10 seconds for 2 minutes 30: the count restarts
		// with each minute-long window instead of adding up forever.
		counts := make([]int64, 0, 16)
		for range 16 {
			counts = append(counts, i.Incr(t.Context(), "test-key", time.Minute))
			assert.Positive(t, mr.TTL("test-key"), "the key always has an expiry")
			assert.LessOrEqual(t, mr.TTL("test-key"), time.Minute)
			mr.FastForward(10 * time.Second)
		}
		assert.Equal(t, []int64{1, 2, 3, 4, 5, 6, 1, 2, 3, 4, 5, 6, 1, 2, 3, 4}, counts)
	})

	t.Run("the expiry runs from the first increment", func(t *testing.T) {
		i, mr := getMemoryInstance(t)

		i.Incr(t.Context(), "test-key", time.Minute)
		mr.FastForward(45 * time.Second)
		i.Incr(t.Context(), "test-key", time.Minute)
		assert.Equal(t, 15*time.Second, mr.TTL("test-key"))
	})

	t.Run("a counter left without an expiry gets one", func(t *testing.T) {
		i, mr := getMemoryInstance(t)
		require.NoError(t, mr.Set("test-key", "1263"))
		require.Zero(t, mr.TTL("test-key"))

		assert.Equal(t, int64(1264), i.Incr(t.Context(), "test-key", time.Minute))
		assert.Equal(t, time.Minute, mr.TTL("test-key"))
	})

	t.Run("a ttl of 0 or less still makes the key expire", func(t *testing.T) {
		i, mr := getMemoryInstance(t)

		i.Incr(t.Context(), "test-key", 0)
		assert.Equal(t, time.Second, mr.TTL("test-key"))
	})

	t.Run("the prefix applies", func(t *testing.T) {
		i, mr := getMemoryInstance(t, "prefix")

		i.Incr(t.Context(), "test-key", time.Minute)
		assert.True(t, mr.Exists("prefix:test-key"))
	})

	t.Run("offline returns zero", func(t *testing.T) {
		i, _ := getInstance(t, false)

		got := i.Incr(t.Context(), "test-key", time.Minute)
		assert.Equal(t, int64(0), got)
	})

	t.Run("redis error returns zero", func(t *testing.T) {
		i, mr := getMemoryInstance(t)
		mr.SetError("server down")

		got := i.Incr(t.Context(), "test-key", time.Minute)
		assert.Equal(t, int64(0), got)
	})
}

func TestStore_Delete(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectDel("test-key").SetVal(1)

		i.Delete(t.Context(), "test-key")
	})

	t.Run("offline is a no-op", func(t *testing.T) {
		i, _ := getInstance(t, false)

		i.Delete(t.Context(), "test-key")
	})

	t.Run("redis error is logged but does not panic", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectDel("test-key").SetErr(assert.AnError)

		i.Delete(t.Context(), "test-key")
	})
}

func TestStore_DeleteMany(t *testing.T) {
	t.Run("deletes every key in one pipeline", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectDel("a").SetVal(1)
		mock.ExpectDel("b").SetVal(0)

		i.DeleteMany(t.Context(), "a", "b")
		require.NoError(t, mock.ExpectationsWereMet())
	})

	t.Run("no key and offline are no-ops", func(t *testing.T) {
		i, _ := getInstance(t, true)
		i.DeleteMany(t.Context())

		off, _ := getInstance(t, false)
		off.DeleteMany(t.Context(), "a")
	})
}

func TestStore_Once(t *testing.T) {
	t.Run("cache miss calls fn and caches", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("once-key").RedisNil()
		mock.ExpectSet("once-key", `"computed"`, time.Minute).SetVal("OK")

		var dest string
		err := i.Once(t.Context(), "once-key", &dest, time.Minute, func(_ context.Context) (any, error) {
			return "computed", nil
		})
		require.NoError(t, err)
		assert.Equal(t, "computed", dest)
	})

	t.Run("cache hit returns cached value", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("once-key").SetVal(`"cached"`)

		var dest string
		err := i.Once(t.Context(), "once-key", &dest, time.Minute, func(_ context.Context) (any, error) {
			t.Error("fn should not be called on cache hit")
			return nil, nil
		})
		require.NoError(t, err)
		assert.Equal(t, "cached", dest)
	})

	t.Run("forceRefresh bypasses cache", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectSet("once-key", `"refreshed"`, time.Minute).SetVal("OK")

		var dest string
		err := i.Once(t.Context(), "once-key", &dest, time.Minute, func(_ context.Context) (any, error) {
			return "refreshed", nil
		}, true)
		require.NoError(t, err)
		assert.Equal(t, "refreshed", dest)
	})

	t.Run("offline calls fn without caching", func(t *testing.T) {
		i, _ := getInstance(t, false)

		var dest string
		err := i.Once(t.Context(), "once-key", &dest, time.Minute, func(_ context.Context) (any, error) {
			return "from-fn", nil
		})
		require.NoError(t, err)
		assert.Equal(t, "from-fn", dest)
	})

	t.Run("fn error is returned", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectGet("once-key").RedisNil()

		var dest string
		err := i.Once(t.Context(), "once-key", &dest, time.Minute, func(_ context.Context) (any, error) {
			return nil, assert.AnError
		})
		require.ErrorIs(t, err, assert.AnError)
	})

	t.Run("non-pointer dest returns error", func(t *testing.T) {
		i, _ := getInstance(t, false)

		dest := "not-a-pointer"
		err := i.Once(t.Context(), "once-key", dest, time.Minute, func(_ context.Context) (any, error) {
			return "value", nil
		})
		require.ErrorIs(t, err, cachestore.ErrInvalidValue)
	})
}
