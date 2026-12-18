// Package metrics holds the Prometheus metrics of the server: packages
// register them in init (generated from go-enum declarations, see
// README.md), and the exporter serves them. Ours are named
// `bp_<package>_<category>_<name>`, with an optional instance prefix.
package metrics

import (
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/prometheus/client_golang/prometheus"
	dto "github.com/prometheus/client_model/go"
	"go.uber.org/zap"
)

// Type is the type of a metric.
type Type string

const (
	// TypeCounter only goes up (requests, errors).
	TypeCounter Type = "counter"
	// TypeGauge goes up and down (requests in flight).
	TypeGauge Type = "gauge"
	// TypeHistogram counts observations in buckets (durations, sizes).
	TypeHistogram Type = "histogram"
	// TypeGaugeFunc is a gauge computed when read, without labels.
	TypeGaugeFunc Type = "gaugefunc"
)

// Namespace starts the name of every metric of ours.
const Namespace = "bp"

// DefaultMaxSeries bounds the label combinations of a metric when its
// declaration does not.
const DefaultMaxSeries = 100

// Spec declares a metric of a category.
type Spec struct {
	// Package and Category are set by the category the metric is
	// declared in.
	Package  string
	Category string
	Name     string
	// Help is the English description shown by Prometheus.
	Help string
	// Labels are the label names, in the order values are given.
	Labels []string
	// MaxSeries bounds the label combinations: 0 is [DefaultMaxSeries].
	MaxSeries int
	// Buckets are the upper bounds of a histogram's buckets, increasing.
	Buckets []float64
}

// ErrInvalidSpec is what registration panics with for a declaration it
// refuses.
var ErrInvalidSpec = errors.New("invalid metric")

var (
	namePattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)
	// reservedLabels are the label names Prometheus uses itself.
	reservedLabels = []string{"le", "quantile", "job", "instance"}

	mu         sync.Mutex
	packages   = map[string]*Package{}
	registry   = prometheus.NewRegistry()
	logger     = zap.NewNop()
	registered = map[string]bool{}
)

// Package is a package of metrics, by its categories.
type Package struct {
	name       string
	categories map[string]bool
}

// Category is a category of metrics of a package, which declares them.
type Category struct {
	pkg  string
	name string
}

// RegisterPackage declares a package of metrics, and returns it; declaring
// it again returns the same.
func RegisterPackage(name string) *Package {
	mu.Lock()
	defer mu.Unlock()
	if !namePattern.MatchString(name) {
		panic(fmt.Errorf("%w: package %q", ErrInvalidSpec, name))
	}
	if packages[name] == nil {
		packages[name] = &Package{name: name, categories: map[string]bool{}}
	}
	return packages[name]
}

// RegisterCategory declares a category of the package; declaring it twice
// panics: two declarations would share its metrics.
func (p *Package) RegisterCategory(name string) *Category {
	mu.Lock()
	defer mu.Unlock()
	if !namePattern.MatchString(name) || p.categories[name] {
		panic(fmt.Errorf("%w: category %q of package %q, invalid or declared twice", ErrInvalidSpec, name, p.name))
	}
	p.categories[name] = true
	return &Category{pkg: p.name, name: name}
}

// SetLogger sets where refused label values are logged; nothing is logged
// until then.
func SetLogger(l *zap.Logger) {
	mu.Lock()
	defer mu.Unlock()
	logger = l
}

// Gatherer gathers every metric: ours, named `<prefix>_bp_...` when a
// prefix is given, and the standard ones (Go runtime, process, database
// pools) under their usual names.
func Gatherer(prefix string) prometheus.Gatherer {
	return prometheus.Gatherers{prometheus.DefaultGatherer, prefixed{prefix: prefix}}
}

// FullName is a metric's name, without the instance prefix.
func (s Spec) FullName() string {
	return Namespace + "_" + s.Package + "_" + s.Category + "_" + s.Name
}

// prefixed gathers our metrics with a prefix to their names.
type prefixed struct {
	prefix string
}

func (p prefixed) Gather() ([]*dto.MetricFamily, error) {
	families, err := registry.Gather()
	if p.prefix == "" || err != nil {
		return families, err
	}
	for _, f := range families {
		f.Name = new(p.prefix + "_" + f.GetName())
	}
	return families, nil
}

// register checks a declaration, sets its defaults, and registers the
// collector `build` makes of it.
func register(s *Spec, kind Type, build func() prometheus.Collector) {
	mu.Lock()
	defer mu.Unlock()
	if err := check(s, kind); err != nil {
		panic(err)
	}
	name := s.FullName()
	if registered[name] {
		panic(fmt.Errorf("%w: %s declared twice", ErrInvalidSpec, name))
	}
	if err := registry.Register(build()); err != nil {
		panic(fmt.Errorf("%w: %s: %w", ErrInvalidSpec, name, err))
	}
	registered[name] = true
}

// check checks a declaration under the lock, and sets its defaults.
func check(s *Spec, kind Type) error {
	invalid := func(what string) error {
		return fmt.Errorf("%w: %s: %s", ErrInvalidSpec, s.FullName(), what)
	}
	if p := packages[s.Package]; p == nil || !p.categories[s.Category] {
		return invalid("undeclared package or category")
	}
	if !namePattern.MatchString(s.Name) {
		return invalid("bad name")
	}
	if s.Help == "" {
		return invalid("no help")
	}
	if kind == TypeCounter && s.Name != "total" && !strings.HasSuffix(s.Name, "_total") {
		return invalid("a counter's name ends in total")
	}
	if kind == TypeGaugeFunc && len(s.Labels) > 0 {
		return invalid("a gauge computed when read has no labels")
	}
	if what := checkLabels(s.Labels); what != "" {
		return invalid(what)
	}
	if what := checkBuckets(s, kind); what != "" {
		return invalid(what)
	}
	if s.MaxSeries < 0 {
		return invalid("negative max series")
	}
	if s.MaxSeries == 0 {
		s.MaxSeries = DefaultMaxSeries
	}
	return nil
}

// checkLabels tells what is wrong with label names, empty when nothing.
func checkLabels(labels []string) string {
	for k, l := range labels {
		if !namePattern.MatchString(l) || slices.Contains(reservedLabels, l) || slices.Contains(labels[:k], l) {
			return fmt.Sprintf("bad, reserved or repeated label %q", l)
		}
	}
	return ""
}

// checkBuckets tells what is wrong with the buckets of a declaration,
// empty when nothing, and gives a histogram the default ones.
func checkBuckets(s *Spec, kind Type) string {
	if kind != TypeHistogram {
		if len(s.Buckets) > 0 {
			return "buckets on a metric that is not a histogram"
		}
		return ""
	}
	if len(s.Buckets) == 0 {
		s.Buckets = prometheus.DefBuckets
	}
	if !slices.IsSorted(s.Buckets) || len(slices.Compact(slices.Clone(s.Buckets))) != len(s.Buckets) {
		return "buckets not increasing"
	}
	return ""
}
