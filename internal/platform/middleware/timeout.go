package middleware

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
)

// Timeout propagates a cooperative deadline to database/cache operations.
// It never runs Gin handlers in a second goroutine: the context and writer
// remain owned by the request goroutine. Handlers must honor cancellation.
func Timeout(d time.Duration) gin.HandlerFunc {
	return TimeoutByRoute(d, nil)
}

// TimeoutByRoute preserves cooperative cancellation with explicit transfer budgets.
func TimeoutByRoute(d time.Duration, overrides map[string]time.Duration) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := d
		if n := overrides[c.Request.Method+" "+c.FullPath()]; n != 0 {
			limit = n
		}
		ctx, cancel := context.WithCancel(c.Request.Context())
		if limit >= 0 {
			cancel()
			ctx, cancel = context.WithTimeout(c.Request.Context(), limit)
		}
		defer cancel()
		c.Request = c.Request.WithContext(ctx)
		c.Next()
	}
}
