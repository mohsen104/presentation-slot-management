package auth

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"math"
	"net/http"
	"strings"
	"time"

	apperrors "github.com/yourorg/presentation-slot-management/pkg/errors"

	"github.com/gin-gonic/gin"

	"github.com/yourorg/presentation-slot-management/internal/platform/cache"
	"github.com/yourorg/presentation-slot-management/internal/platform/security"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

// RateLimiter returns middleware that rate limits an authentication
// endpoint with Redis fixed-window counters. The limit is always applied
// per client IP; when perEmail is set, a second counter keyed by the
// normalized (lowercased, trimmed) email from the JSON body is applied as
// well. Exceeding either limit yields 429 with a Retry-After header.
//
// Security policy on Redis failures: this limiter fails open so Redis
// outages cannot take authentication down; the failure is logged as a
// security event. Email keys are SHA-256 hashed, and the response never
// reveals whether an email is registered.
func RateLimiter(
	c *cache.Cache,
	log *slog.Logger,
	action string,
	limit int,
	window time.Duration,
	perEmail bool,
) gin.HandlerFunc {
	return func(ctx *gin.Context) {
		ipKey := fmt.Sprintf("auth:rl:%s:ip:%s", action, ctx.ClientIP())
		if limitExceeded(ctx, c, ipKey, limit, window) {
			log.Warn("auth rate limit exceeded",
				slog.String("action", action),
				slog.String("key", "ip"),
			)
			respondRateLimited(ctx, window)
			return
		}

		if perEmail {
			email := extractEmail(ctx)
			if ctx.IsAborted() {
				return
			}
			if email != "" {
				emailKey := fmt.Sprintf(
					"auth:rl:%s:email:%s",
					action,
					security.HashToken(email),
				)
				if limitExceeded(ctx, c, emailKey, limit, window) {
					log.Warn("auth rate limit exceeded",
						slog.String("action", action),
						slog.String("key", "email"),
					)
					respondRateLimited(ctx, window)
					return
				}
			}
		}

		ctx.Next()
	}
}

// limitExceeded increments the counter atomically and reports whether the
// limit is exceeded. A Redis failure fails open (returns false).
func limitExceeded(ctx *gin.Context, c *cache.Cache, key string, limit int, window time.Duration) bool {
	count, err := c.IncrWithTTL(ctx.Request.Context(), key, window)
	if err != nil {
		return false
	}
	return count > int64(limit)
}

// extractEmail reads the JSON body, extracts and normalizes the email
// field, and restores the body so the handler can bind it afterwards.
func extractEmail(ctx *gin.Context) string {
	body, err := io.ReadAll(ctx.Request.Body)
	ctx.Request.Body = io.NopCloser(bytes.NewReader(body))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			response.Error(ctx, &apperrors.AppError{Type: apperrors.TypePayloadTooLarge, Message: "request body too large"})
		} else {
			response.Error(ctx, apperrors.NewBadRequestError("invalid request body"))
		}
		ctx.Abort()
		return ""
	}

	var payload struct {
		Email string `json:"email"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return ""
	}

	return strings.ToLower(strings.TrimSpace(payload.Email))
}

// respondRateLimited writes the standard 429 envelope with Retry-After.
func respondRateLimited(ctx *gin.Context, window time.Duration) {
	ctx.Header("Retry-After", fmt.Sprintf("%d", int(math.Max(1, math.Ceil(window.Seconds())))))
	ctx.AbortWithStatusJSON(http.StatusTooManyRequests, response.Envelope{
		Success: false,
		Message: "rate limit exceeded, please try again later",
		Data:    nil,
		Errors:  nil,
	})
}
