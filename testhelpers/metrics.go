package testhelpers

import (
	"testing"

	"github.com/stretchr/testify/require"

	"busypeople.tech/server/internal/pkg/metrics"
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
// than read.
func WatchMetric(t testing.TB, name string, labels ...string) func(delta float64) {
	t.Helper()
	m := make(map[string]string, len(labels)/2)
	for k := 0; k+1 < len(labels); k += 2 {
		m[labels[k]] = labels[k+1]
	}
	before := MetricValue(t, name, m)
	return func(delta float64) {
		t.Helper()
		require.InDelta(t, before+delta, MetricValue(t, name, m), 1e-9, "%s%v moved by", name, m)
	}
}
