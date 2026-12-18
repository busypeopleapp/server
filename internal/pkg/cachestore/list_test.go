package cachestore_test

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/cachestore"
)

func TestStore_ListPush(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectLPush("my-list", []string{"a", "b"}).SetVal(2)

		err := i.ListPush(t.Context(), "my-list", "a", "b")
		require.NoError(t, err)
	})

	t.Run("offline returns ErrOffline", func(t *testing.T) {
		i, _ := getInstance(t, false)

		err := i.ListPush(t.Context(), "my-list", "a")
		require.ErrorIs(t, err, cachestore.ErrOffline)
	})

	t.Run("redis error", func(t *testing.T) {
		i, mock := getInstance(t, true)
		mock.ExpectLPush("my-list", []string{"a"}).SetErr(assert.AnError)

		err := i.ListPush(t.Context(), "my-list", "a")
		require.ErrorIs(t, err, assert.AnError)
	})
}

func TestStore_ListPopValues(t *testing.T) {
	t.Run("offline returns ErrOffline", func(t *testing.T) {
		i, _ := getInstance(t, false)

		vals, err := i.ListPopValues(t.Context(), "my-list")
		require.ErrorIs(t, err, cachestore.ErrOffline)
		assert.Nil(t, vals)
	})
}
