package cachestore

import (
	"context"
	"errors"
	"time"

	redis "github.com/redis/go-redis/v9"

	"busypeople.tech/server/internal/pkg/log"
)

// ListPush pushes values to the head of a list in the cache.
func (s *Store) ListPush(ctx context.Context, key string, values ...string) error {
	if !s.IsOnline() {
		return ErrOffline
	}
	start := time.Now()
	err := s.Client.LPush(ctx, s.ListKey(key), values).Err()
	record("list_push", start, okOrError(err))
	return err
}

// ListPopValues atomically moves a list to a processing key, retrieves all values, and deletes it.
func (s *Store) ListPopValues(ctx context.Context, key string) ([]string, error) {
	if !s.IsOnline() {
		return nil, ErrOffline
	}
	start := time.Now()
	values, err := s.popValues(ctx, key)
	record("list_pop", start, okOrError(err))
	return values, err
}

func (s *Store) popValues(ctx context.Context, key string) ([]string, error) {
	newKey := s.ListKey(key) + ":processing-" + s.instanceName

	// Rename the original list to a temporary processing list
	// Next push will create a new list
	err := s.Client.Rename(ctx, s.ListKey(key), newKey).Err()
	if err != nil {
		if errors.Is(err, redis.Nil) {
			return nil, nil
		}
		return nil, err
	}

	// Retrieve all values from the processing list
	values, err := s.Client.LRange(ctx, newKey, 0, -1).Result()
	if err != nil {
		return nil, err
	}

	// Delete the processing list
	if err = s.Client.Del(ctx, newKey).Err(); err != nil {
		log.Failure(s.logger, "failed to delete processing list", err)
	}
	return values, nil
}
