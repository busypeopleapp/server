package cachestore_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func Test_Store_setHeartbeat(t *testing.T) {
	t.Run("happy path", func(t *testing.T) {
		i, mock := getInstance(t, false)
		require.False(t, i.IsOnline(), "should not be online before heartbeat is set")

		mock.ExpectPing().SetVal("PONG")
		mock.ExpectPing().SetErr(assert.AnError)
		i.SetHeartbeat(time.Second)
		time.Sleep(100 * time.Millisecond) // wait for first ping to complete
		require.True(t, i.IsOnline(), "should be online after heartbeat is set")
		time.Sleep(1 * time.Second) // wait for second ping to fail
		require.False(t, i.IsOnline(), "should not be online after failed ping")
	})
}
