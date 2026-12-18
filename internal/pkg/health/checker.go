package health

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"go.uber.org/zap"
)

// Report is the health of the server: the worst of its checks, and each
// check's result.
type Report struct {
	// Status is the worst status of the checks, green when there is none.
	Status Status
	// CheckedAt is when the checks ran.
	CheckedAt time.Time
	// Checks are the results, by check name.
	Checks map[string]CheckReport
}

// CheckReport is the result of one check, and how long it took.
type CheckReport struct {
	Result

	// Duration is how long the check took.
	Duration time.Duration
}

// initialTimeout bounds the reading of the settings until the timeout
// setting has been read once.
const initialTimeout = 2 * time.Second

// Checker runs the health checks of the modules.
type Checker struct {
	checks   []Check
	logger   *zap.Logger
	settings Settings

	// mu serializes the runs: concurrent callers wait for the running one
	// and share its report.
	mu   sync.Mutex
	last *Report
	// timeout is the last timeout read: it bounds the next reading of the
	// settings, so that a hung settings store cannot hang the readiness.
	timeout time.Duration
}

// New creates a checker of the given checks.
func New(settings Settings, checks []Check, logger *zap.Logger) *Checker {
	sorted := make([]Check, 0, len(checks))
	for _, c := range checks {
		if c.Func != nil {
			sorted = append(sorted, c)
		}
	}
	sort.SliceStable(sorted, func(a, b int) bool { return sorted[a].Name < sorted[b].Name })

	return &Checker{
		checks:   sorted,
		logger:   logger,
		settings: settings,
		timeout:  initialTimeout,
	}
}

// Run runs all the checks in parallel, each within the timeout, and reports
// them. A report younger than the cache TTL is returned again instead. A
// check that times out or panics is red. Both durations are settings.
func (c *Checker) Run(ctx context.Context) Report {
	c.mu.Lock()
	defer c.mu.Unlock()

	// The checks run on their own context: a probe that hangs up must not
	// leave a canceled report to the next ones.
	runCtx := context.WithoutCancel(ctx)

	timeout, cacheTTL := c.readSettings(runCtx)
	if c.last != nil && cacheTTL > 0 && time.Since(c.last.CheckedAt) < cacheTTL {
		return *c.last
	}
	report := Report{
		CheckedAt: time.Now(),
		Checks:    make(map[string]CheckReport, len(c.checks)),
	}
	results := make([]CheckReport, len(c.checks))
	var wg sync.WaitGroup
	for idx, check := range c.checks {
		wg.Go(func() {
			results[idx] = c.runOne(runCtx, check, timeout)
		})
	}
	wg.Wait()

	statuses := make([]Status, 0, len(results))
	for idx, check := range c.checks {
		res := results[idx]
		report.Checks[check.Name] = res
		statuses = append(statuses, res.Status)
		ChecksStatus.Set(float64(res.Status.Severity()), check.Name)
		ChecksDurationSeconds.Observe(res.Duration.Seconds(), check.Name)
		if res.Status != StatusGreen {
			c.logger.Warn("health check is not green",
				zap.String("check", check.Name),
				zap.Stringer("status", res.Status),
				zap.String("message", res.Message),
			)
		}
	}
	report.Status = Worst(statuses...)

	c.last = &report
	return report
}

// readSettings reads the timeout and the cache TTL, in that order, within
// the last timeout read.
func (c *Checker) readSettings(ctx context.Context) (time.Duration, time.Duration) {
	ctx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()
	if t := c.settings.Timeout(ctx); t > 0 {
		c.timeout = t
	}
	return c.timeout, c.settings.CacheTTL(ctx)
}

// runOne runs a check within the timeout.
func (c *Checker) runOne(ctx context.Context, check Check, timeout time.Duration) CheckReport {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	start := time.Now()
	done := make(chan Result, 1)
	go func() {
		defer func() {
			if p := recover(); p != nil {
				c.logger.Error("health check panicked", zap.String("check", check.Name), zap.Any("panic", p))
				done <- Red(fmt.Sprintf("check panicked: %v", p), nil)
			}
		}()
		done <- check.Func(ctx)
	}()

	var res Result
	select {
	case res = <-done:
	case <-ctx.Done():
		res = Red("check timed out after "+timeout.String(), nil)
	}
	if !res.Status.IsValid() {
		res.Status = StatusRed
	}
	return CheckReport{Result: res, Duration: time.Since(start)}
}
