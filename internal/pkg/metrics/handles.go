package metrics

import (
	"sync/atomic"

	"github.com/prometheus/client_golang/prometheus"
)

// Counter is a counter, by its labels.
type Counter struct {
	vec   *prometheus.CounterVec
	guard *guard
}

// Gauge is a gauge, by its labels.
type Gauge struct {
	vec   *prometheus.GaugeVec
	guard *guard
}

// Histogram is a histogram, by its labels.
type Histogram struct {
	vec   *prometheus.HistogramVec
	guard *guard
}

// GaugeFunc is a gauge computed when read, by the function [GaugeFunc.Use]
// sets; 0 until then.
type GaugeFunc struct {
	fn atomic.Pointer[func() float64]
}

// Counter declares and registers a counter of the category: it panics on
// a declaration it refuses.
func (cat *Category) Counter(s Spec) *Counter {
	s.Package, s.Category = cat.pkg, cat.name
	c := &Counter{}
	register(&s, TypeCounter, func() prometheus.Collector {
		c.vec = prometheus.NewCounterVec(prometheus.CounterOpts{Name: s.FullName(), Help: s.Help}, s.Labels)
		c.guard = newGuard(s)
		return c.vec
	})
	return c
}

// Gauge declares and registers a gauge of the category: it panics on a
// declaration it refuses.
func (cat *Category) Gauge(s Spec) *Gauge {
	s.Package, s.Category = cat.pkg, cat.name
	g := &Gauge{}
	register(&s, TypeGauge, func() prometheus.Collector {
		g.vec = prometheus.NewGaugeVec(prometheus.GaugeOpts{Name: s.FullName(), Help: s.Help}, s.Labels)
		g.guard = newGuard(s)
		return g.vec
	})
	return g
}

// Histogram declares and registers a histogram of the category: it panics
// on a declaration it refuses. No buckets means Prometheus's default ones.
func (cat *Category) Histogram(s Spec) *Histogram {
	s.Package, s.Category = cat.pkg, cat.name
	h := &Histogram{}
	register(&s, TypeHistogram, func() prometheus.Collector {
		h.vec = prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name: s.FullName(), Help: s.Help, Buckets: s.Buckets,
		}, s.Labels)
		h.guard = newGuard(s)
		return h.vec
	})
	return h
}

// GaugeFunc declares and registers a gauge of the category computed when
// read: it panics on a declaration it refuses.
func (cat *Category) GaugeFunc(s Spec) *GaugeFunc {
	s.Package, s.Category = cat.pkg, cat.name
	g := &GaugeFunc{}
	register(&s, TypeGaugeFunc, func() prometheus.Collector {
		return prometheus.NewGaugeFunc(prometheus.GaugeOpts{Name: s.FullName(), Help: s.Help}, g.value)
	})
	return g
}

// Add adds v (not negative) to the counter of the label values.
func (c *Counter) Add(v float64, labels ...string) {
	if v < 0 {
		return
	}
	c.vec.WithLabelValues(c.guard.check(labels)...).Add(v)
}

// Add adds v (negative to remove) to the gauge of the label values.
func (g *Gauge) Add(v float64, labels ...string) {
	g.vec.WithLabelValues(g.guard.check(labels)...).Add(v)
}

// Set sets the gauge of the label values.
func (g *Gauge) Set(v float64, labels ...string) {
	g.vec.WithLabelValues(g.guard.check(labels)...).Set(v)
}

// Observe records a value in the histogram of the label values.
func (h *Histogram) Observe(v float64, labels ...string) {
	h.vec.WithLabelValues(h.guard.check(labels)...).Observe(v)
}

// Use sets how the gauge is computed; nil reads 0 again.
func (g *GaugeFunc) Use(fn func() float64) {
	if fn == nil {
		g.fn.Store(nil)
		return
	}
	g.fn.Store(&fn)
}

func (g *GaugeFunc) value() float64 {
	if fn := g.fn.Load(); fn != nil {
		return (*fn)()
	}
	return 0
}
