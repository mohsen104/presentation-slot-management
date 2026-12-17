// Package cache provides a Redis client with context-aware helpers shared
// across the application (caching, rate limiting, etc.).
package cache

import (
	"context"
	"fmt"
	"time"

	"github.com/redis/go-redis/v9"

	"github.com/yourorg/presentation-slot-management/internal/platform/config"
)

// Cache wraps a Redis client.
type Cache struct {
	client *redis.Client
	prefix string
}

// NewCache creates and validates a new Redis client from the given
// configuration. It pings Redis before returning so startup fails fast if
// Redis is unreachable.
func NewCache(ctx context.Context, cfg config.RedisConfig) (*Cache, error) {
	client := redis.NewClient(&redis.Options{
		Addr:     cfg.Addr,
		Password: cfg.Password,
		DB:       cfg.DB,
	})

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("cache: failed to ping redis: %w", err)
	}

	return &Cache{client: client, prefix: cfg.KeyPrefix}, nil
}

// Client exposes the underlying Redis client for advanced use cases
// (e.g. feature-specific commands not wrapped by this package).
// Raw commands must scope logical keys with Key before use.
// Key scopes every logical key to a project and environment.
func (c *Cache) Key(key string) string {
	if c.prefix == "" {
		return key
	}
	return c.prefix + ":" + key
}
func (c *Cache) Client() *redis.Client {
	return c.client
}

// Get retrieves a string value by key. It returns redis.Nil (wrapped) if
// the key does not exist; callers should check errors.Is(err, redis.Nil).
func (c *Cache) Get(ctx context.Context, key string) (string, error) {
	return c.client.Get(ctx, c.Key(key)).Result()
}

// Set stores a string value with an optional expiration (0 means no
// expiration).
func (c *Cache) Set(ctx context.Context, key, value string, ttl time.Duration) error {
	return c.client.Set(ctx, c.Key(key), value, ttl).Err()
}

// Del removes one or more keys.
func (c *Cache) Del(ctx context.Context, keys ...string) error {
	scoped := make([]string, len(keys))
	for i, key := range keys {
		scoped[i] = c.Key(key)
	}
	return c.client.Del(ctx, scoped...).Err()
}

// Incr atomically increments the integer value stored at key, returning the
// value after the increment. Commonly used for rate limiting counters.
func (c *Cache) Incr(ctx context.Context, key string) (int64, error) {
	return c.client.Incr(ctx, c.Key(key)).Result()
}

// incrWithTTLScript atomically increments a counter and sets its TTL only
// when the counter is created, so the window starts on the first hit and
// concurrent increments can never reset or drop the expiration.
var incrWithTTLScript = redis.NewScript(`
local value = redis.call("INCR", KEYS[1])
if value == 1 then
    redis.call("PEXPIRE", KEYS[1], ARGV[1])
end
return value
`)

// IncrWithTTL atomically increments the counter at key and, when the key is
// new, sets its expiration in a single Redis operation. It is the preferred
// primitive for fixed-window rate limiting and failure counters.
func (c *Cache) IncrWithTTL(ctx context.Context, key string, ttl time.Duration) (int64, error) {
	res, err := incrWithTTLScript.Run(ctx, c.client, []string{c.Key(key)}, int64(ttl/time.Millisecond)).Int64()
	if err != nil {
		return 0, fmt.Errorf("cache: failed to increment key: %w", err)
	}
	return res, nil
}

// TTL returns the remaining time-to-live of the given key, or 0 when the
// key does not exist or has no expiration set.
func (c *Cache) TTL(ctx context.Context, key string) (time.Duration, error) {
	ttl, err := c.client.TTL(ctx, c.Key(key)).Result()
	if err != nil {
		return 0, fmt.Errorf("cache: failed to read ttl: %w", err)
	}
	if ttl < 0 {
		return 0, nil
	}
	return ttl, nil
}

// Expire sets a TTL on an existing key.
func (c *Cache) Expire(ctx context.Context, key string, ttl time.Duration) error {
	return c.client.Expire(ctx, c.Key(key), ttl).Err()
}

// HealthCheck reports whether Redis is reachable.
func (c *Cache) HealthCheck(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()

	return c.client.Ping(ctx).Err()
}

// Close gracefully closes the Redis client.
func (c *Cache) Close() error {
	return c.client.Close()
}
