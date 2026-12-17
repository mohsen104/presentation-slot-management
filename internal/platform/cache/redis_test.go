package cache_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
)

func TestNamespacesIsolateSharedRedis(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR required")
	}
	ctx := context.Background()
	prefix := uuid.NewString()
	a, err := cache.NewCache(ctx, config.RedisConfig{Addr: addr, KeyPrefix: prefix + ":a"})
	require.NoError(t, err)
	defer a.Close()
	b, err := cache.NewCache(ctx, config.RedisConfig{Addr: addr, KeyPrefix: prefix + ":b"})
	require.NoError(t, err)
	defer b.Close()
	defer a.Del(ctx, "counter")
	defer b.Del(ctx, "counter")
	for i := int64(1); i <= 3; i++ {
		n, e := a.IncrWithTTL(ctx, "counter", time.Minute)
		require.NoError(t, e)
		require.Equal(t, i, n)
	}
	n, err := b.IncrWithTTL(ctx, "counter", time.Minute)
	require.NoError(t, err)
	require.Equal(t, int64(1), n)
	require.NoError(t, a.Del(ctx, "counter"))
	v, err := b.Get(ctx, "counter")
	require.NoError(t, err)
	require.Equal(t, "1", v)
}
