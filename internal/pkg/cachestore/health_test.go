package cachestore_test

import (
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/cachestore"
	"busypeople.tech/server/internal/pkg/health"
)

// slowPing is the health setting's default.
const slowPing = 200 * time.Millisecond

func TestStore_CheckHealth_Green(t *testing.T) {
	s, mock := getInstance(t, true)
	mock.ExpectPing().SetVal("PONG")

	res := s.CheckHealth(t.Context(), slowPing)

	assert.Equal(t, health.StatusGreen, res.Status)
	assert.Contains(t, res.Details, "latency_ms")
}

func TestStore_CheckHealth_OfflineIsYellow(t *testing.T) {
	s, mock := getInstance(t, false)
	mock.ExpectPing().SetErr(errors.New("connection refused"))

	res := s.CheckHealth(t.Context(), slowPing)

	assert.Equal(t, health.StatusYellow, res.Status)
	assert.Equal(t, "the cache is offline", res.Message)
}

func TestStore_CheckHealth_Disabled(t *testing.T) {
	s := cachestore.NewStore(nil, "", zap.NewNop())

	res := s.CheckHealth(t.Context(), slowPing)

	assert.Equal(t, health.StatusGreen, res.Status)
	assert.Equal(t, false, res.Details["enabled"])
}
