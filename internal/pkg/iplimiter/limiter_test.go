package iplimiter_test

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"

	"busypeople.tech/server/internal/pkg/iplimiter"
)

func TestLimiter_Allow(t *testing.T) {
	l, now := iplimiter.New(2, time.Minute), time.Now()
	assert.True(t, l.Allow("192.0.2.1", now))
	assert.True(t, l.Allow("192.0.2.1", now))
	assert.False(t, l.Allow("192.0.2.1", now), "the limit is reached")
	assert.True(t, l.Allow("192.0.2.2", now), "each address has its own count")
	assert.True(t, l.Allow("192.0.2.1", now.Add(time.Minute)), "a new window")

	assert.True(t, l.Allow("not an address", now))
	assert.True(t, l.Allow("", now))
	assert.False(t, l.Allow("another", now), "what is not an address shares one count")
}
