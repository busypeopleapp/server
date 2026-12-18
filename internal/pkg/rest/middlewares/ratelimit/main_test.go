package ratelimit_test

import (
	"testing"

	"github.com/stretchr/testify/require"
	"go.uber.org/fx/fxtest"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/rest/middlewares/ratelimit"
	"busypeople.tech/server/pkg/config"
	cacheMock "busypeople.tech/server/testhelpers/mocks/internals/cachestore"
)

type mocks struct {
	cache *cacheMock.Storer
	lc    *fxtest.Lifecycle
}

func getInstance(t testing.TB) (*ratelimit.Middleware, mocks) {
	t.Helper()

	c := cacheMock.NewStorer(t)
	lc := fxtest.NewLifecycle(t)

	// Mirrors the module's fx config provider so tests can keep driving the
	// middleware through REST_RATELIMIT_* environment variables.
	cfg, err := config.Parse[ratelimit.Config]("REST_RATELIMIT")
	require.NoError(t, err)

	m := ratelimit.New(cfg, c, zap.NewNop())
	ratelimit.RegisterHooks(lc, m)

	return m, mocks{
		cache: c,
		lc:    lc,
	}
}

func getEnabledInstance(t testing.TB) (*ratelimit.Middleware, mocks) {
	t.Helper()

	t.Setenv("REST_RATELIMIT_ENABLED", "true")
	t.Setenv("REST_RATELIMIT_ANONYMOUS", "10")
	t.Setenv("REST_RATELIMIT_AUTHENTICATED", "20")
	t.Setenv("REDIS_ENABLED", "true")

	m, mk := getInstance(t)
	require.NoError(t, mk.lc.Start(t.Context()))

	return m, mk
}
