package metrics_test

import (
	"strings"
	"testing"
	"time"

	"github.com/prometheus/common/expfmt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/metrics"
	"busypeople.tech/server/internal/pkg/metrics/example"
)

// scrape is what Prometheus reads of the metrics named `names`.
func scrape(t *testing.T, names ...string) string {
	t.Helper()
	var b strings.Builder
	families, err := metrics.Gatherer("").Gather()
	require.NoError(t, err)
	for _, f := range families {
		for _, n := range names {
			if f.GetName() == n {
				_, err = expfmt.MetricFamilyToText(&b, f)
				require.NoError(t, err)
			}
		}
	}
	return b.String()
}

func TestGeneratedHandles(t *testing.T) {
	example.RequestsTotal.Inc("GET", "/calendars/{id}", 200)
	example.RequestsTotal.Add(2, "GET", "/calendars/{id}", 200)
	example.RequestsInFlight.Inc()
	example.RequestsInFlight.Inc()
	example.RequestsInFlight.Dec()
	example.RequestsDurationSeconds.Since(time.Now().Add(-50*time.Millisecond), "/calendars")
	example.PoolErrorsTotal.Inc("timeout", true)
	example.PoolSize.Use(func() float64 { return 7 })

	out := scrape(t, "bp_example_requests_total", "bp_example_requests_in_flight",
		"bp_example_requests_duration_seconds", "bp_example_pool_errors_total", "bp_example_pool_size")
	assert.Contains(t, out, `bp_example_requests_total{method="GET",route="/calendars/{id}",status="200"} 3`)
	assert.Contains(t, out, "bp_example_requests_in_flight 1", "two in, one out")
	assert.Contains(t, out, `bp_example_requests_duration_seconds_bucket{route="/calendars",le="0.1"} 1`)
	assert.Contains(t, out, `bp_example_pool_errors_total{retried="true",type="timeout"} 1`)
	assert.Contains(t, out, "bp_example_pool_size 7")
}

func TestPrefix(t *testing.T) {
	example.RequestsInFlight.Set(4)
	families, err := metrics.Gatherer("toto").Gather()
	require.NoError(t, err)
	var ours, standard bool
	for _, f := range families {
		name := f.GetName()
		assert.False(t, strings.HasPrefix(name, "bp_"), "every metric of ours is prefixed: %s", name)
		ours = ours || name == "toto_bp_example_requests_in_flight"
		standard = standard || name == "go_goroutines"
	}
	assert.True(t, ours)
	assert.True(t, standard, "standard metrics keep their names")
}

func TestLabelGuard(t *testing.T) {
	t.Run("identifiers panic in tests", func(t *testing.T) {
		for _, v := range []string{
			"019e06b5-c039-7d20-b172-7efe683205ba", "someone@example.com", "123456789",
			"aVeryLongRandomLookingToken123456", strings.Repeat("x", 65),
		} {
			assert.Panics(t, func() { example.PoolErrorsTotal.Inc(v, false) }, v)
		}
	})

	t.Run("and count as rejected otherwise", func(t *testing.T) {
		metrics.SetStrict(false)
		t.Cleanup(func() { metrics.SetStrict(true) })
		example.PoolErrorsTotal.Inc("019e06b5-c039-7d20-b172-7efe683205ba", false)
		assert.Contains(t, scrape(t, "bp_example_pool_errors_total"), `type="rejected"`)
	})

	t.Run("past the limit, combinations count as other", func(t *testing.T) {
		// RequestsDuration keeps 10 routes.
		for k := range 15 {
			example.RequestsDurationSeconds.Observe(0.01, "/route/"+string(rune('a'+k)))
		}
		out := scrape(t, "bp_example_requests_duration_seconds")
		assert.Contains(t, out, `route="other"`)
		assert.Equal(t, 10+1, strings.Count(out, "bp_example_requests_duration_seconds_count{"), "10 routes and other")
	})
}

func TestDeclarations(t *testing.T) {
	cat := metrics.RegisterPackage("tests").RegisterCategory("decl")
	first, again := metrics.RegisterPackage("tests"), metrics.RegisterPackage("tests")
	assert.Same(t, first, again, "a package is declared once")
	for name, s := range map[string]metrics.Spec{
		"no help":        {Name: "x_total"},
		"bad name":       {Name: "X-y_total", Help: "x"},
		"reserved label": {Name: "x_total", Help: "x", Labels: []string{"le"}},
		"repeated label": {Name: "x_total", Help: "x", Labels: []string{"a", "a"}},
		"buckets":        {Name: "x_total", Help: "x", Buckets: []float64{1}},
	} {
		assert.Panics(t, func() { cat.Counter(s) }, name)
	}
	assert.Panics(t, func() {
		//nolint:promlinter // what is tested: a counter not ending in total
		cat.Counter(metrics.Spec{Name: "requests", Help: "x"})
	}, "a counter's name ends in total")
	assert.Panics(t, func() {
		cat.Histogram(metrics.Spec{Name: "h", Help: "x", Buckets: []float64{1, 0.5}})
	}, "buckets not increasing")
	assert.Panics(t, func() { cat.GaugeFunc(metrics.Spec{Name: "f", Help: "x", Labels: []string{"a"}}) },
		"a gauge computed when read has no labels")
	assert.Panics(t, func() { metrics.RegisterPackage("tests").RegisterCategory("decl") },
		"a category declared twice")
	c := cat.Counter(metrics.Spec{Name: "ok_total", Help: "fine"})
	assert.Panics(t, func() { cat.Counter(metrics.Spec{Name: "ok_total", Help: "again"}) }, "a metric declared twice")
	c.Add(-1)
	assert.Empty(t, scrape(t, "bp_tests_decl_ok_total"), "negative adds are ignored")
	c.Add(2)
	assert.Contains(t, scrape(t, "bp_tests_decl_ok_total"), "bp_tests_decl_ok_total 2")
}
