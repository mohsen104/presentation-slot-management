package metrics

import (
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
)

func (m *Metrics) HTTPMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if c.Request.URL.Path == "/metrics" {
			c.Next()
			return
		}

		start := time.Now()

		m.HTTPRequestsInFlight.Inc()
		defer m.HTTPRequestsInFlight.Dec()

		defer func() {
			duration := time.Since(start).Seconds()

			route := c.FullPath()
			if route == "" {
				route = "unmatched"
			}

			method := c.Request.Method
			status := strconv.Itoa(c.Writer.Status())

			m.HTTPRequestsTotal.WithLabelValues(
				method,
				route,
				status,
			).Inc()

			m.HTTPRequestDuration.WithLabelValues(
				method,
				route,
			).Observe(duration)
		}()
		c.Next()
	}
}
