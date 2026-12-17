package auth

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
)

const profileCacheKeyPrefix = "auth:profile:v3:"

type ProfileCache struct {
	cache *cache.Cache
	ttl   time.Duration
}

func NewProfileCache(c *cache.Cache, ttl time.Duration) *ProfileCache {
	return &ProfileCache{cache: c, ttl: ttl}
}
func (p *ProfileCache) keys(id uuid.UUID) []string {
	return []string{p.cache.Key(profileCacheKeyPrefix + id.String()), p.cache.Key(profileCacheKeyPrefix + id.String() + ":generation")}
}

var readProfile = redis.NewScript(`return {redis.call('GET',KEYS[1]) or '', redis.call('GET',KEYS[2]) or '0'}`)
var fillProfile = redis.NewScript(`if (redis.call('GET',KEYS[2]) or '0') ~= ARGV[1] then return 0 end; redis.call('SET',KEYS[1],ARGV[2],'PX',ARGV[3]);return 1`)
var invalidateProfile = redis.NewScript(`redis.call('INCR',KEYS[2]);redis.call('DEL',KEYS[1]);return 1`)

// Snapshot atomically captures cached content and its invalidation generation.
func (p *ProfileCache) Snapshot(ctx context.Context, id uuid.UUID) (*ProfileResponse, string, error) {
	values, err := readProfile.Run(ctx, p.cache.Client(), p.keys(id)).StringSlice()
	if err != nil {
		return nil, "", err
	}
	if values[0] == "" {
		return nil, values[1], nil
	}
	var profile ProfileResponse
	if err := json.Unmarshal([]byte(values[0]), &profile); err != nil {
		return nil, values[1], nil
	}
	return &profile, values[1], nil
}

// Fill only publishes if no update invalidated the snapshot while DB was read.
func (p *ProfileCache) Fill(ctx context.Context, id uuid.UUID, generation string, profile ProfileResponse) error {
	if generation == "" {
		return nil
	} // A failed snapshot must never populate the cache.
	raw, err := json.Marshal(profile)
	if err != nil {
		return err
	}
	return fillProfile.Run(ctx, p.cache.Client(), p.keys(id), generation, string(raw), max(int64(1), p.ttl.Milliseconds())).Err()
}
func (p *ProfileCache) InvalidateProfile(ctx context.Context, id uuid.UUID) error {
	if err := invalidateProfile.Run(ctx, p.cache.Client(), p.keys(id)).Err(); err != nil {
		return fmt.Errorf("invalidate profile: %w", err)
	}
	return nil
}
