package cachestore

import (
	"context"
	"time"
)

// Storer defines the interface for a cache store.
type Storer interface {
	// Delete removes a cache key.
	Delete(ctx context.Context, key string)
	// DeleteMany removes cache keys in one round trip.
	DeleteMany(ctx context.Context, keys ...string)
	// Exists checks if value exists in cache.
	Exists(ctx context.Context, key string) bool
	// Get gets a value from cache.
	Get(ctx context.Context, key string, dest any) error
	// Incr increments a counter (by 1 when by is not given) and returns its new value. The counter
	// counts over a fixed window: the key expires ttl after its first increment, never later.
	Incr(ctx context.Context, key string, ttl time.Duration, by ...int64) int64
	// ListPopValues pops all values from a list in the cache.
	ListPopValues(ctx context.Context, key string) ([]string, error)
	// ListPush pushes values to a list in the cache.
	ListPush(ctx context.Context, key string, values ...string) error
	// Once runs a func once and cache its results for next calls.
	// It will check if the key exists in cache, if it does, it will return the cached value.
	// If the key does not exist, it will run the function, cache its result and return it.
	Once(ctx context.Context, key string, dest any, expiration time.Duration, fn OnceFn, forceRefresh ...bool) error
	// Set sets a value in cache.
	Set(ctx context.Context, key string, value any, expiration time.Duration) error
	// TTL returns the time to live of a cache key, if exists.
	TTL(ctx context.Context, key string) time.Duration
}
