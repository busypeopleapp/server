package health_test

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"

	"busypeople.tech/server/internal/pkg/health"
	healthMocks "busypeople.tech/server/testhelpers/mocks/internals/health"
)

// durations are health settings with a 1 second timeout and the given
// cache TTL.
func durations(t *testing.T, cacheTTL time.Duration) *healthMocks.Settings {
	t.Helper()
	s := healthMocks.NewSettings(t)
	s.EXPECT().Timeout(mock.Anything).Return(time.Second).Maybe()
	s.EXPECT().CacheTTL(mock.Anything).Return(cacheTTL).Maybe()
	return s
}

func check(name string, res health.Result) health.Check {
	return health.Check{Name: name, Func: func(context.Context) health.Result { return res }}
}

func TestChecker_Run_AllGreen(t *testing.T) {
	c := health.New(durations(t, 0), []health.Check{
		check("db", health.Green(map[string]any{"latency_ms": 1})),
		check("cachestore", health.Green(nil)),
	}, zap.NewNop())

	r := c.Run(t.Context())

	assert.Equal(t, health.StatusGreen, r.Status)
	require.Len(t, r.Checks, 2)
	assert.Equal(t, health.StatusGreen, r.Checks["db"].Status)
	assert.Equal(t, 1, r.Checks["db"].Details["latency_ms"])
	assert.False(t, r.CheckedAt.IsZero())
}

func TestChecker_Run_WorstWins(t *testing.T) {
	c := health.New(durations(t, 0), []health.Check{
		check("db", health.Green(nil)),
		check("mailing", health.Yellow("last send failed", nil)),
	}, zap.NewNop())
	assert.Equal(t, health.StatusYellow, c.Run(t.Context()).Status)

	c = health.New(durations(t, 0), []health.Check{
		check("db", health.Red("write database is down", nil)),
		check("mailing", health.Yellow("last send failed", nil)),
	}, zap.NewNop())
	r := c.Run(t.Context())
	assert.Equal(t, health.StatusRed, r.Status)
	assert.Equal(t, "write database is down", r.Checks["db"].Message)
}

func TestChecker_Run_NoChecks(t *testing.T) {
	c := health.New(durations(t, 0), nil, zap.NewNop())
	r := c.Run(t.Context())
	assert.Equal(t, health.StatusGreen, r.Status)
	assert.Empty(t, r.Checks)
}

func TestChecker_Run_Timeout(t *testing.T) {
	c := health.New(durations(t, 0), []health.Check{{
		Name: "slow",
		Func: func(context.Context) health.Result {
			<-time.After(5 * time.Second)
			return health.Green(nil)
		},
	}}, zap.NewNop())

	start := time.Now()
	r := c.Run(t.Context())

	assert.Less(t, time.Since(start), 3*time.Second)
	assert.Equal(t, health.StatusRed, r.Status)
	assert.Contains(t, r.Checks["slow"].Message, "timed out")
}

func TestChecker_Run_Panic(t *testing.T) {
	c := health.New(durations(t, 0), []health.Check{{
		Name: "broken",
		Func: func(context.Context) health.Result { panic("boom") },
	}}, zap.NewNop())

	r := c.Run(t.Context())

	assert.Equal(t, health.StatusRed, r.Status)
	assert.Contains(t, r.Checks["broken"].Message, "boom")
}

func TestChecker_Run_InvalidStatusIsRed(t *testing.T) {
	c := health.New(durations(t, 0), []health.Check{
		check("odd", health.Result{Status: "purple"}),
	}, zap.NewNop())

	assert.Equal(t, health.StatusRed, c.Run(t.Context()).Status)
}

func TestChecker_Run_Cache(t *testing.T) {
	var runs atomic.Int32
	counting := health.Check{Name: "db", Func: func(context.Context) health.Result {
		runs.Add(1)
		return health.Green(nil)
	}}

	cached := health.New(durations(t, time.Minute), []health.Check{counting}, zap.NewNop())
	cached.Run(t.Context())
	cached.Run(t.Context())
	assert.Equal(t, int32(1), runs.Load())

	runs.Store(0)
	uncached := health.New(durations(t, 0), []health.Check{counting}, zap.NewNop())
	uncached.Run(t.Context())
	uncached.Run(t.Context())
	assert.Equal(t, int32(2), runs.Load())
}

func TestChecker_Run_CanceledCaller(t *testing.T) {
	c := health.New(durations(t, 0), []health.Check{{
		Name: "db",
		Func: func(ctx context.Context) health.Result {
			if ctx.Err() != nil {
				return health.Red("canceled", nil)
			}
			return health.Green(nil)
		},
	}}, zap.NewNop())

	ctx, cancel := context.WithCancel(t.Context())
	cancel()

	assert.Equal(t, health.StatusGreen, c.Run(ctx).Status)
}

func TestChecker_Run_SettingsRead(t *testing.T) {
	s := healthMocks.NewSettings(t)
	s.EXPECT().Timeout(mock.Anything).Return(100 * time.Millisecond).Once()
	s.EXPECT().CacheTTL(mock.Anything).Return(time.Duration(0)).Once()
	c := health.New(s, []health.Check{{
		Name: "slow",
		Func: func(context.Context) health.Result {
			<-time.After(2 * time.Second)
			return health.Green(nil)
		},
	}}, zap.NewNop())

	start := time.Now()
	r := c.Run(t.Context())

	assert.Less(t, time.Since(start), time.Second)
	assert.Equal(t, "check timed out after 100ms", r.Checks["slow"].Message)
}

func TestWorst(t *testing.T) {
	assert.Equal(t, health.StatusGreen, health.Worst())
	assert.Equal(t, health.StatusYellow, health.Worst(health.StatusGreen, health.StatusYellow))
	assert.Equal(t, health.StatusRed, health.Worst(health.StatusRed, health.StatusYellow))
	assert.Equal(t, health.StatusRed, health.Worst("purple"))
}
