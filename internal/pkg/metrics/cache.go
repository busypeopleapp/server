package metrics

import (
	"context"
	"sync"
	"time"

	"go.uber.org/zap"
)

const (
	// cacheTTL is how long a value read from a shared store serves the
	// gauges reading it: those of one scrape share one query.
	cacheTTL = time.Second
	// cacheTimeout bounds one read of the store.
	cacheTimeout = 2 * time.Second
)

// Cache serves the value a gauge computes from a shared store (database,
// Redis): read at most once a second, bounded to 2 seconds, and the last
// value read when it fails (the failure is logged). A failed read is not
// retried before the second is over either, so the gauges sharing a Cache
// of a store that is down do not each wait for it. Gauges of the same query
// share one Cache.
type Cache[T any] struct {
	logger *zap.Logger
	load   func(context.Context) (T, error)
	what   string

	mu   sync.Mutex
	at   time.Time
	last T
}

// NewCache creates a cache of what `load` reads; what names it in the log
// ("the outbox backlog").
func NewCache[T any](what string, logger *zap.Logger, load func(context.Context) (T, error)) *Cache[T] {
	return &Cache[T]{what: what, logger: logger, load: load}
}

// Get is the value, read from the store at most once a second, failed
// reads included; the last one read when it cannot be (the zero value
// before any).
func (c *Cache[T]) Get() T {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.at.IsZero() && time.Since(c.at) < cacheTTL {
		return c.last
	}
	ctx, cancel := context.WithTimeout(context.Background(), cacheTimeout)
	defer cancel()
	v, err := c.load(ctx)
	c.at = time.Now()
	if err != nil {
		c.logger.Warn("failed to read "+c.what+" for metrics", zap.Error(err))
		return c.last
	}
	c.last = v
	return c.last
}
