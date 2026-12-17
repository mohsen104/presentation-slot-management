package middleware

import (
	"log/slog"
	"time"

	"github.com/gin-gonic/gin"
)

// Logger returns a middleware that logs every request/response with
// structured fields, including the request ID and correlation ID for
// end-to-end tracing.
func Logger(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		path := c.Request.URL.Path

		defer func() {
			latency := time.Since(start)
			status := c.Writer.Status()

			attrs := []any{
				slog.String("method", c.Request.Method),
				slog.String("path", path),
				slog.Int("status", status),
				slog.Duration("latency", latency),
				slog.String("client_ip", c.ClientIP()),
				slog.String("request_id", c.GetString(ContextKeyRequestID)),
				slog.String("correlation_id", c.GetString(ContextKeyCorrelationID)),
			}

			for _, entry := range c.Errors {
				log.Error("request error", slog.String("error", entry.Err.Error()), slog.String("request_id", c.GetString(ContextKeyRequestID)))
			}
			switch {
			case status >= 500:
				log.Error("http request", attrs...)
			case status >= 400:
				log.Warn("http request", attrs...)
			default:
				log.Info("http request", attrs...)
			}
		}()
		c.Next()
	}
}
