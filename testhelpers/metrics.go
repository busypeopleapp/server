package testhelpers

import (
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/metrics"
)

const (
	// metricDelta is how close to the expected value a metric must be.
	metricDelta = 1e-9
	// metricWait is how long a metric has to reach the expected value.
	metricWait = 2 * time.Second
)

// MetricValue is the value of a series of a metric, as Prometheus reads
// it (without prefix): a counter's or a gauge's value, a histogram's
// count of observations; 0 when the series does not exist yet. Metrics
// are global: compare values before and after.
func MetricValue(t testing.TB, name string, labels map[string]string) float64 {
	t.Helper()
	families, err := metrics.Gatherer("").Gather()
	require.NoError(t, err)
	for _, f := range families {
		if f.GetName() != name {
			continue
		}
	series:
		for _, m := range f.GetMetric() {
			if len(m.GetLabel()) != len(labels) {
				continue
			}
			for _, l := range m.GetLabel() {
				if labels[l.GetName()] != l.GetValue() {
					continue series
				}
			}
			switch {
			case m.GetCounter() != nil:
				return m.GetCounter().GetValue()
			case m.GetGauge() != nil:
				return m.GetGauge().GetValue()
			case m.GetHistogram() != nil:
				return float64(m.GetHistogram().GetSampleCount())
			}
		}
	}
	return 0
}

// WatchMetric starts watching a series of a metric, given by its name and
// label names and values (`"result", "ok"`): the returned function asserts
// it moved by `delta` since. Metrics are global, so tests compare rather
// than read. It waits for the metric to get there: code often counts what it
// did right after doing it, when the test may already see the result.
func WatchMetric(t testing.TB, name string, labels ...string) func(delta float64) {
	t.Helper()
	m := make(map[string]string, len(labels)/2)
	for k := 0; k+1 < len(labels); k += 2 {
		m[labels[k]] = labels[k+1]
	}
	before := MetricValue(t, name, m)
	return func(delta float64) {
		t.Helper()
		want, value := before+delta, MetricValue(t, name, m)
		for deadline := time.Now().Add(metricWait); math.Abs(value-want) > metricDelta && time.Now().Before(deadline); {
			time.Sleep(time.Millisecond)
			value = MetricValue(t, name, m)
		}
		require.InDelta(t, want, value, metricDelta, "%s%v moved by", name, m)
	}
}
