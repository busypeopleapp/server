package metrics_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/metrics"
)

func TestCache(t *testing.T) {
	reads := 0
	c := metrics.NewCache("a count", zap.NewNop(), func(context.Context) (int, error) {
		reads++
		return reads * 10, nil
	})
	assert.Equal(t, 10, c.Get())
	assert.Equal(t, 10, c.Get(), "served from the cache")
	assert.Equal(t, 1, reads)

	failures := 0
	failing := metrics.NewCache("a count", zap.NewNop(), func(context.Context) (int, error) {
		failures++
		return 0, errors.New("down")
	})
	assert.Equal(t, 0, failing.Get(), "the zero value before any read")
	assert.Equal(t, 0, failing.Get())
	assert.Equal(t, 1, failures, "a failed read is not retried within the second")
}

func TestCache_KeepsTheLastValueWhenTheStoreFails(t *testing.T) {
	down := false
	c := metrics.NewCache("a count", zap.NewNop(), func(context.Context) (int, error) {
		if down {
			return 0, errors.New("down")
		}
		return 7, nil
	})
	assert.Equal(t, 7, c.Get())
	down = true
	time.Sleep(1100 * time.Millisecond)
	assert.Equal(t, 7, c.Get(), "the last value read")
}
