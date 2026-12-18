package cachestore_test

import (
	"testing"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/cachestore"
)

func TestStore_Key(t *testing.T) {
	t.Run("without prefix", func(t *testing.T) {
		i, _ := getInstance(t, true)
		assert.Equal(t, "my-key", i.Key("my-key"))
	})

	t.Run("with prefix", func(t *testing.T) {
		i, _ := getInstance(t, true, "pfx")
		assert.Equal(t, "pfx:my-key", i.Key("my-key"))
	})

	t.Run("slugifies key", func(t *testing.T) {
		i, _ := getInstance(t, true)
		assert.Equal(t, "hello-world", i.Key("Hello World"))
	})
}

func TestStore_ListKey(t *testing.T) {
	t.Run("without prefix", func(t *testing.T) {
		i, _ := getInstance(t, true)
		assert.Equal(t, "my-list", i.ListKey("my-list"))
	})

	t.Run("with prefix", func(t *testing.T) {
		i, _ := getInstance(t, true, "pfx")
		assert.Equal(t, "pfx:lists:my-list", i.ListKey("my-list"))
	})
}

func TestStore_IsOnline(t *testing.T) {
	t.Run("online", func(t *testing.T) {
		i, _ := getInstance(t, true)
		assert.True(t, i.IsOnline())
	})

	t.Run("offline", func(t *testing.T) {
		i, _ := getInstance(t, false)
		assert.False(t, i.IsOnline())
	})

	t.Run("nil client is offline", func(t *testing.T) {
		i := cachestore.NewStore(nil, "", nil)
		assert.False(t, i.IsOnline())
	})
}

func TestStore_SetOnline(t *testing.T) {
	i, _ := getInstance(t, false)

	assert.False(t, i.IsOnline())
	i.SetOnline(true)
	assert.True(t, i.IsOnline())
	i.SetOnline(false)
	assert.False(t, i.IsOnline())
}
