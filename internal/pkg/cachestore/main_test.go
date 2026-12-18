package cachestore_test

import (
	"testing"

	"github.com/alicebob/miniredis/v2"
	"github.com/go-redis/redismock/v9"
	redis "github.com/redis/go-redis/v9"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
)

func getInstance(t testing.TB, online bool, prefix ...string) (*cachestore.Store, redismock.ClientMock) {
	t.Helper()

	client, mock := redismock.NewClientMock()

	t.Cleanup(func() {
		require.NoError(t, mock.ExpectationsWereMet())
		if err := client.Close(); err != nil {
			t.Errorf("failed to close redis client: %v", err)
		}
	})

	prefixKey := ""
	if len(prefix) > 0 {
		prefixKey = prefix[0]
	}

	instance := cachestore.NewStore(client, prefixKey, zap.NewNop())
	instance.SetOnline(online)
	return instance, mock
}

// getMemoryInstance is an online store on an in-memory Redis (miniredis),
// whose clock tests move with FastForward.
func getMemoryInstance(t testing.TB, prefix ...string) (*cachestore.Store, *miniredis.Miniredis) {
	t.Helper()

	mr := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: mr.Addr()})
	t.Cleanup(func() {
		if err := client.Close(); err != nil {
			t.Errorf("failed to close redis client: %v", err)
		}
	})

	prefixKey := ""
	if len(prefix) > 0 {
		prefixKey = prefix[0]
	}

	instance := cachestore.NewStore(client, prefixKey, zap.NewNop())
	instance.SetOnline(true)
	return instance, mr
}
