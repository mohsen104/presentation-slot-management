package auth

import (
	"context"
	"time"

	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
)

// Redis key prefixes for the failed-attempt counter and the lockout flag.
// Keys are hashed so raw email addresses never appear in Redis.
const (
	failKeyPrefix = "auth:fail:"
	lockKeyPrefix = "auth:lock:"
)

// LoginGuard tracks failed login attempts per normalized email in Redis
// and applies a temporary, progressively longer lockout once a threshold
// is exceeded. Counters are TTL-based, so lockout is never permanent.
//
// Security policy on Redis failures: guard operations fail open. Rate
// limiting and lockout are defense-in-depth layers; password verification
// and refresh-token security never depend on Redis availability. Every
// failure event is logged by the service regardless.
type LoginGuard struct {
	cache *cache.Cache
	cfg   config.AuthConfig
}

// NewLoginGuard creates a LoginGuard backed by the given Redis cache.
func NewLoginGuard(c *cache.Cache, cfg config.AuthConfig) *LoginGuard {
	return &LoginGuard{cache: c, cfg: cfg}
}

// RetryAfter returns the remaining lockout duration for the email, or 0
// when the account is not locked.
func (g *LoginGuard) RetryAfter(ctx context.Context, email string) time.Duration {
	ttl, err := g.cache.TTL(ctx, g.lockKey(email))
	if err != nil || ttl <= 0 {
		return 0
	}
	return ttl
}

// RecordFailure increments the failed-attempt counter for the email and,
// when the configured threshold is reached, sets a lockout flag with a
// progressively longer TTL. It returns the lock duration applied (0 when
// the account is not locked by this failure).
func (g *LoginGuard) RecordFailure(ctx context.Context, email string) time.Duration {
	count, err := g.cache.IncrWithTTL(ctx, g.failKey(email), g.cfg.FailureWindow)
	if err != nil {
		return 0
	}

	if count < int64(g.cfg.MaxFailedAttempts) {
		return 0
	}

	lockTTL := g.backoff(count)
	_ = g.cache.Set(ctx, g.lockKey(email), "1", lockTTL)
	return lockTTL
}

// Reset clears the failure counter and lockout flag after a successful
// authentication.
func (g *LoginGuard) Reset(ctx context.Context, email string) {
	_ = g.cache.Del(ctx, g.failKey(email), g.lockKey(email))
}

// backoff doubles the base lockout duration for every consecutive failure
// beyond the threshold, capped at the configured maximum so lockout can
// never become permanent.
func (g *LoginGuard) backoff(failures int64) time.Duration {
	over := failures - int64(g.cfg.MaxFailedAttempts)
	if over > 16 {
		over = 16
	}

	duration := g.cfg.LockoutBaseDuration * time.Duration(int64(1)<<uint(over))
	if duration > g.cfg.LockoutMaxDuration {
		return g.cfg.LockoutMaxDuration
	}

	return duration
}

func (g *LoginGuard) failKey(email string) string {
	return failKeyPrefix + security.HashToken(email)
}

func (g *LoginGuard) lockKey(email string) string {
	return lockKeyPrefix + security.HashToken(email)
}
