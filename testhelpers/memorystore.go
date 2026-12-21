package testhelpers

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"time"

	"busypeople.tech/server/internal/pkg/cachestore"
)

// ErrCacheMiss is the error of [MemoryStore.Get] for a missing key.
var ErrCacheMiss = errors.New("cache miss")

// MemoryStore is an in-memory [cachestore.Storer] for tests whose code
// keeps and reads values: they go through JSON, as with Redis. Time does
// not pass on its own: values expire only when a test lets it pass
// ([MemoryStore.Elapse]).
type MemoryStore struct {
	mtx    sync.Mutex
	values map[string][]byte
	// ttls is the time left to the values kept with an expiration.
	ttls   map[string]time.Duration
	counts map[string]int64
	lists  map[string][]string
}

var _ cachestore.Storer = (*MemoryStore)(nil)

// NewMemoryStore creates an empty in-memory store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{
		values: map[string][]byte{}, ttls: map[string]time.Duration{},
		counts: map[string]int64{}, lists: map[string][]string{},
	}
}

// Delete implements [cachestore.Storer].
func (s *MemoryStore) Delete(_ context.Context, key string) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	delete(s.values, key)
	delete(s.ttls, key)
	delete(s.counts, key)
	delete(s.lists, key)
}

// DeleteMany implements [cachestore.Storer].
func (s *MemoryStore) DeleteMany(ctx context.Context, keys ...string) {
	for _, key := range keys {
		s.Delete(ctx, key)
	}
}

// Elapse lets d pass: the values kept with an expiration within d are
// gone.
func (s *MemoryStore) Elapse(d time.Duration) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	for key, left := range s.ttls {
		if left <= d {
			delete(s.values, key)
			delete(s.ttls, key)
			continue
		}
		s.ttls[key] = left - d
	}
}

// Exists implements [cachestore.Storer].
func (s *MemoryStore) Exists(_ context.Context, key string) bool {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	_, ok := s.values[key]
	return ok
}

// Get implements [cachestore.Storer].
func (s *MemoryStore) Get(_ context.Context, key string, dest any) error {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	v, ok := s.values[key]
	if !ok {
		return ErrCacheMiss
	}
	return json.Unmarshal(v, dest)
}

// Incr implements [cachestore.Storer].
func (s *MemoryStore) Incr(_ context.Context, key string, _ time.Duration, by ...int64) int64 {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	n := int64(1)
	if len(by) > 0 {
		n = by[0]
	}
	s.counts[key] += n
	return s.counts[key]
}

// ListPopValues implements [cachestore.Storer].
func (s *MemoryStore) ListPopValues(_ context.Context, key string) ([]string, error) {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	values := s.lists[key]
	delete(s.lists, key)
	return values, nil
}

// ListPush implements [cachestore.Storer].
func (s *MemoryStore) ListPush(_ context.Context, key string, values ...string) error {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.lists[key] = append(s.lists[key], values...)
	return nil
}

// Once implements [cachestore.Storer].
func (s *MemoryStore) Once(
	ctx context.Context,
	key string,
	dest any,
	expiration time.Duration,
	fn cachestore.OnceFn,
	forceRefresh ...bool,
) error {
	if len(forceRefresh) == 0 || !forceRefresh[0] {
		if err := s.Get(ctx, key, dest); err == nil {
			return nil
		}
	}
	v, err := fn(ctx)
	if err != nil {
		return err
	}
	if err = s.Set(ctx, key, v, expiration); err != nil {
		return err
	}
	return s.Get(ctx, key, dest)
}

// Set implements [cachestore.Storer].
func (s *MemoryStore) Set(_ context.Context, key string, value any, expiration time.Duration) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	s.mtx.Lock()
	defer s.mtx.Unlock()
	s.values[key] = b
	if expiration > 0 {
		s.ttls[key] = expiration
	} else {
		delete(s.ttls, key)
	}
	return nil
}

// TTL implements [cachestore.Storer]: a minute for any key kept.
func (s *MemoryStore) TTL(_ context.Context, key string) time.Duration {
	s.mtx.Lock()
	defer s.mtx.Unlock()
	if _, ok := s.values[key]; ok {
		return time.Minute
	}
	return 0
}
