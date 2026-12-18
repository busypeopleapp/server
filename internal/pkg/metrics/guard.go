package metrics

import (
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"go.uber.org/zap"
)

const (
	// LabelOther replaces the label values of a combination past a
	// metric's MaxSeries.
	LabelOther = "other"
	// LabelRejected replaces a label value that looks like an identifier.
	LabelRejected = "rejected"
	// maxLabelLength is the longest label value kept.
	maxLabelLength = 64
)

// identifierPatterns are the shapes of label values refused: UUIDs (and
// so IDV7), email addresses, long numbers, long random-looking tokens.
var identifierPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?i)[0-9a-f]{8}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{4}-?[0-9a-f]{12}`),
	regexp.MustCompile(`[^\s@]+@[^\s@]+\.[^\s@]+`),
	regexp.MustCompile(`[0-9]{7,}`),
	regexp.MustCompile(`[A-Za-z0-9_-]{24,}`),
}

// strict makes a refused label value panic: on in tests, so a bad label
// fails before it ships.
var strict atomic.Bool

// SetStrict makes label values that look like identifiers panic (true),
// or count as [LabelRejected] (false, the default outside tests).
func SetStrict(on bool) {
	strict.Store(on)
}

// guard keeps a metric's label values bounded: identifiers are refused,
// and combinations past its limit are folded together.
type guard struct {
	name      string
	labels    []string
	max       int
	mu        sync.Mutex
	seen      map[string]bool
	warnedMax bool
	warned    map[string]bool
}

func newGuard(s Spec) *guard {
	return &guard{name: s.FullName(), labels: s.Labels, max: s.MaxSeries, seen: map[string]bool{},
		warned: map[string]bool{}}
}

// check returns the label values to record: a value that looks like an
// identifier becomes [LabelRejected] (a panic in tests), and a new
// combination past the limit becomes [LabelOther] for every label. Each
// is logged once per metric (and label).
func (g *guard) check(values []string) []string {
	if len(values) != len(g.labels) {
		// The generated handles always give them all: a bug.
		panic("metrics: " + g.name + " takes " + strings.Join(g.labels, ", "))
	}
	if len(values) == 0 {
		return values
	}
	out := make([]string, len(values))
	g.mu.Lock()
	defer g.mu.Unlock()
	for k, v := range values {
		out[k] = v
		if looksLikeIdentifier(v) {
			if strict.Load() {
				panic("metrics: " + g.name + ": label " + g.labels[k] + " looks like an identifier: " + v)
			}
			out[k] = LabelRejected
			if !g.warned[g.labels[k]] {
				g.warned[g.labels[k]] = true
				logger.Warn("metric label value refused: it looks like an identifier",
					zap.String("metric", g.name), zap.String("label", g.labels[k]))
			}
		}
	}
	key := strings.Join(out, "\x00")
	if g.seen[key] {
		return out
	}
	if len(g.seen) >= g.max {
		if !g.warnedMax {
			g.warnedMax = true
			logger.Warn("metric label combinations past their limit: counted as other",
				zap.String("metric", g.name), zap.Int("max", g.max))
		}
		for k := range out {
			out[k] = LabelOther
		}
		return out
	}
	g.seen[key] = true
	return out
}

// looksLikeIdentifier tells a value looks like an identifier, an email
// or a token, or is too long to be a bounded label.
func looksLikeIdentifier(v string) bool {
	if len(v) > maxLabelLength {
		return true
	}
	for _, p := range identifierPatterns {
		if p.MatchString(v) {
			return true
		}
	}
	return false
}

func init() {
	strict.Store(testing.Testing())
}
