package middleware

import (
	"fmt"
	"math"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"

	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/config"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

// RateLimiter returns a Redis-backed fixed-window rate limiting middleware,
// keyed per client IP. Limits are configurable via RateLimitConfig.
func RateLimiter(c *cache.Cache, cfg config.RateLimitConfig) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		if ctx.FullPath() == "/live" || ctx.FullPath() == "/ready" || ctx.FullPath() == "/health" || ctx.FullPath() == "/metrics" {
			ctx.Next()
			return
		}
		key := fmt.Sprintf("rate_limit:%s", ctx.ClientIP())

		count, err := c.IncrWithTTL(ctx.Request.Context(), key, cfg.Window)
		if err != nil {
			// Fail open: if Redis is unavailable, do not block traffic on a
			// non-critical dependency.
			ctx.Next()
			return
		}

		if count > int64(cfg.RequestsPerWindow) {
			ttl, ttlErr := c.TTL(ctx.Request.Context(), key)
			if ttlErr != nil || ttl <= 0 {
				ttl = cfg.Window
			}
			ctx.Header("Retry-After", strconv.Itoa(int(math.Max(1, math.Ceil(ttl.Seconds())))))
			ctx.AbortWithStatusJSON(http.StatusTooManyRequests, response.Envelope{
				Success: false,
				Message: "rate limit exceeded, please try again later",
				Data:    nil,
				Errors:  nil,
			})
			return
		}

		ctx.Next()
	}
}
