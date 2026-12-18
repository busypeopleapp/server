// Package cachestore handles cache storing and.
package cachestore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"time"

	redis "github.com/redis/go-redis/v9"
	"go.uber.org/zap/zapcore"

	"busypeople.tech/server/internal/pkg/log"
)

// OnceFn defines a function that can be run once and cached.
type OnceFn func(ctx context.Context) (any, error)

// Once runs a func once and cache its results for next calls.
// It will check if the key exists in cache, if it does, it will return the cached value.
// If the key does not exist, it will run the function, cache its result and return it.
func (s *Store) Once(
	ctx context.Context,
	key string,
	dest any,
	expiration time.Duration,
	fn OnceFn,
	forceRefresh ...bool,
) error {
	do := func() error {
		destPtr := reflect.ValueOf(dest)
		if destPtr.Kind() != reflect.Pointer || destPtr.IsNil() {
			return fmt.Errorf(
				"%w: dest value is not a pointer but a %s or is nil",
				ErrInvalidValue,
				reflect.TypeOf(dest),
			)
		}
		v, err := fn(ctx)
		if err != nil {
			return err
		}
		indDest := reflect.Indirect(destPtr)
		if !indDest.Type().AssignableTo(reflect.TypeOf(v)) {
			return fmt.Errorf("%w: %T is not assignable to %s", ErrInvalidValue, v, indDest.Type())
		}
		indDest.Set(reflect.ValueOf(v))
		return nil
	}
	if !s.IsOnline() {
		return do()
	}
	if len(forceRefresh) == 0 || !forceRefresh[0] {
		start := time.Now()
		err := s.get(ctx, key, dest)
		switch {
		case err == nil:
			record("once", start, "hit")
			return nil
		case errors.Is(err, ErrNoSuchKey):
			record("once", start, "miss")
		default:
			record("once", start, "error")
			log.FailureAt(s.logger, zapcore.WarnLevel, "failed to get item value from cache", err)
		}
	}
	if err := do(); err != nil {
		return err
	}
	start := time.Now()
	err := s.set(ctx, key, dest, expiration)
	record("set", start, okOrError(err))
	if err != nil {
		log.FailureAt(s.logger, zapcore.WarnLevel, "failed to store item value in cache", err)
	}
	return nil
}

// Set sets a value in cache.
func (s *Store) Set(ctx context.Context, key string, value any, expiration time.Duration) error {
	if !s.IsOnline() {
		return nil
	}
	start := time.Now()
	err := s.set(ctx, key, value, expiration)
	record("set", start, okOrError(err))
	return err
}

func (s *Store) set(ctx context.Context, key string, value any, expiration time.Duration) error {
	b, err := json.Marshal(value)
	if err != nil {
		log.FailureAt(s.logger, zapcore.InfoLevel, "marshalling to json failed", err)
		return fmt.Errorf("%w: %w", ErrInvalidValue, err)
	}
	cmd := s.Client.Set(ctx, s.Key(key), string(b), expiration)
	if cmd.Err() != nil {
		log.FailureAt(s.logger, zapcore.InfoLevel, "failed setting key", cmd.Err())
		return fmt.Errorf("%w: %w", ErrRedisError, cmd.Err())
	}
	return nil
}

// Exists checks if value exists in cache.
func (s *Store) Exists(ctx context.Context, key string) bool {
	if !s.IsOnline() {
		return false
	}
	start := time.Now()
	cmd := s.Client.Exists(ctx, s.Key(key))
	if cmd.Err() != nil {
		log.FailureAt(s.logger, zapcore.InfoLevel, "failed checking if key exists", cmd.Err())
		record("exists", start, "error")
		return false
	}
	if cmd.Val() == 0 {
		record("exists", start, "miss")
		return false
	}
	record("exists", start, "hit")
	return true
}

// TTL returns the time to live of a cache key, if exists.
func (s *Store) TTL(ctx context.Context, key string) time.Duration {
	if !s.IsOnline() {
		return 0
	}
	start := time.Now()
	cmd := s.Client.TTL(ctx, s.Key(key))
	if cmd.Err() != nil {
		log.FailureAt(s.logger, zapcore.InfoLevel, "failed checking key ttl", cmd.Err())
		record("ttl", start, "error")
		return 0
	}
	record("ttl", start, "ok")
	return cmd.Val()
}

// Incr increments a counter (by 1 when by is not given) and returns its new
// value. The counter counts over a fixed window: the key expires ttl after
// its first increment, and later increments never push that expiry back, so
// a caller incrementing more often than ttl still sees the count restart.
// A key found without an expiry gets ttl, so no counter lives forever. The
// increment and the expiry are one atomic script: no key is ever left
// without an expiry. A ttl of 0 or less is taken as one second. Returns 0
// when the store is offline or the increment failed.
func (s *Store) Incr(ctx context.Context, key string, ttl time.Duration, by ...int64) int64 {
	if !s.IsOnline() {
		return 0
	}

	delta := int64(1)
	if len(by) > 0 {
		delta = by[0]
	}

	start := time.Now()
	n, err := s.Client.Eval(ctx, incrScript, []string{s.Key(key)}, delta, max(ttl, time.Second).Milliseconds()).Int64()
	if err != nil {
		log.FailureAt(s.logger, zapcore.InfoLevel, "failed checking to increase", err)
		record("incr", start, "error")
		return 0
	}
	record("incr", start, "ok")
	return n
}

// Get gets a value from cache.
func (s *Store) Get(ctx context.Context, key string, dest any) error {
	if !s.IsOnline() {
		return ErrNoSuchKey
	}
	start := time.Now()
	err := s.get(ctx, key, dest)
	switch {
	case err == nil:
		record("get", start, "hit")
	case errors.Is(err, ErrNoSuchKey):
		record("get", start, "miss")
	default:
		record("get", start, "error")
	}
	return err
}

func (s *Store) get(ctx context.Context, key string, dest any) error {
	rv := reflect.ValueOf(dest)
	if rv.Kind() != reflect.Pointer || rv.IsNil() {
		return fmt.Errorf("%w: dest value is not a pointer but a %s or is nil", ErrInvalidValue, reflect.TypeOf(dest))
	}
	cmd := s.Client.Get(ctx, s.Key(key))
	if errors.Is(cmd.Err(), redis.Nil) {
		return ErrNoSuchKey
	}
	if cmd.Err() != nil {
		log.FailureAt(s.logger, zapcore.InfoLevel, "failed getting key", cmd.Err())
		return fmt.Errorf("%w: %w", ErrRedisError, cmd.Err())
	}
	if err := json.Unmarshal([]byte(cmd.Val()), dest); err != nil {
		return fmt.Errorf("%w: %w", ErrInvalidValue, err)
	}
	return nil
}

// Delete removes a cache key.
func (s *Store) Delete(ctx context.Context, key string) {
	if !s.IsOnline() {
		return
	}
	start := time.Now()
	err := s.Client.Del(ctx, s.Key(key)).Err()
	if err != nil {
		log.FailureAt(s.logger, zapcore.InfoLevel, "failed deleting key", err)
	}
	record("delete", start, okOrError(err))
}

// DeleteMany removes cache keys in one round trip: one pipeline of DEL,
// which a Redis cluster splits by node.
func (s *Store) DeleteMany(ctx context.Context, keys ...string) {
	if !s.IsOnline() || len(keys) == 0 {
		return
	}
	start := time.Now()
	_, err := s.Client.Pipelined(ctx, func(p redis.Pipeliner) error {
		for _, key := range keys {
			p.Del(ctx, s.Key(key))
		}
		return nil
	})
	if err != nil {
		log.FailureAt(s.logger, zapcore.InfoLevel, "failed deleting keys", err)
	}
	record("delete_many", start, okOrError(err))
}

// incrScript increments KEYS[1] by ARGV[1] and, when the key has no expiry
// (it was just created, or was left without one), makes it expire in
// ARGV[2] milliseconds. An existing expiry is kept: the window is fixed.
const incrScript = `local n = redis.call('INCRBY', KEYS[1], ARGV[1])
if redis.call('PTTL', KEYS[1]) < 0 then
  redis.call('PEXPIRE', KEYS[1], ARGV[2])
end
return n`

// record counts an operation on the store and times it.
func record(op string, start time.Time, result string) {
	OpsTotal.Inc(op, result)
	OpsDurationSeconds.Since(start, op)
}

// okOrError is the result of an operation: ok, or error when it failed.
func okOrError(err error) string {
	if err != nil {
		return "error"
	}
	return "ok"
}
