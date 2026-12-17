package middleware

import (
	"log/slog"
	"net/http"
	"runtime/debug"

	"github.com/gin-gonic/gin"

	"github.com/yourorg/presentation-slot-management/pkg/response"
)

// Recovery returns a middleware that recovers from panics in downstream
// handlers, logs the panic with a stack trace, and returns a clean,
// generic error response without leaking internal details to the client.
func Recovery(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		defer func() {
			if r := recover(); r != nil {
				if r == http.ErrAbortHandler {
					panic(r)
				}
				log.Error("panic recovered",
					slog.Any("error", r),
					slog.String("stack", string(debug.Stack())),
					slog.String("request_id", c.GetString(ContextKeyRequestID)),
					slog.String("correlation_id", c.GetString(ContextKeyCorrelationID)),
				)

				c.AbortWithStatusJSON(http.StatusInternalServerError, response.Envelope{
					Success: false,
					Message: "an unexpected error occurred",
					Data:    nil,
					Errors:  nil,
				})
			}
		}()

		c.Next()
	}
}
