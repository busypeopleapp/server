package cachestore

import (
	"errors"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gosimple/slug"
	redis "github.com/redis/go-redis/v9"
	"go.uber.org/zap"

	"busypeople.tech/server/pkg/types"
)

// Store holds a redis client, a cache object and an online flag.
type Store struct {
	// Redis client
	Client redis.Cmdable

	heartbeatTicker *time.Ticker
	instanceName    string
	logger          *zap.Logger
	prefixKey       string
	online          uint32
	onlineMutex     *sync.Mutex
	stop            chan bool

	// Set by New and only used by the module's lifecycle hooks; a Store built
	// with NewStore (tests) leaves it zeroed.
	config Config
}

// NewStore creates a new redis cache store with the given client and prefix key.
func NewStore(client redis.Cmdable, prefixKey string, logger *zap.Logger) *Store {
	return &Store{
		Client: client,

		instanceName: types.NewIDV7Random().String(),
		logger:       logger,
		online:       uint32(0),
		onlineMutex:  &sync.Mutex{},
		prefixKey:    prefixKey,
		stop:         make(chan bool, 1),
	}
}

var (
	// ErrRedisError is returned when an error occurs on redis server.
	ErrRedisError = errors.New("server error")
	// ErrOffline is returned when an operation fails because it needs redis server to be offline.
	ErrOffline = errors.New("server is offline")
	// ErrInvalidValue is returned when trying to set an invalid value in cache.
	ErrInvalidValue = errors.New("invalid value")
	// ErrNoSuchKey is returned when trying to get a key that does not exist.
	ErrNoSuchKey = errors.New("no such key")
)

// Key returns the redis key with the prefix if set.
func (s *Store) Key(key string) string {
	key = makeKeySlug(key)
	if s.prefixKey == "" {
		return key
	}
	return s.prefixKey + ":" + key
}

// ListKey returns the redis key with the prefix if set for a list.
func (s *Store) ListKey(key string) string {
	key = makeKeySlug(key)
	if s.prefixKey == "" {
		return key
	}
	return s.prefixKey + ":lists:" + key
}

// makeKeySlug slugifies a cache key while preserving ':' separators.
func makeKeySlug(key string) string {
	parts := strings.Split(key, ":")
	for i, part := range parts {
		parts[i] = slug.Make(part)
	}
	return strings.Join(parts, ":")
}

// IsOnline tells if the store is online.
func (s *Store) IsOnline() bool {
	return s.Client != nil && atomic.LoadUint32(&s.online) == 1
}

// SetOnline sets the online status of the store.
func (s *Store) SetOnline(online bool) {
	v := uint32(0)
	if online {
		v = 1
	}
	atomic.StoreUint32(&s.online, v)
	OpsUp.Set(float64(v))
}
