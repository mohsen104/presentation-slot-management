package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// BodyLimit rejects requests whose body exceeds maxBytes, protecting the
// server from oversized payloads.
func BodyLimit(maxBytes int64) gin.HandlerFunc {
	return BodyLimitByRoute(maxBytes, nil)
}

// BodyLimitByRoute overrides limits for exact method and route-pattern keys.
func BodyLimitByRoute(maxBytes int64, limits map[string]int64) gin.HandlerFunc {
	return func(c *gin.Context) {
		limit := maxBytes
		if n, ok := limits[c.Request.Method+" "+c.FullPath()]; ok {
			limit = n
		}
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, limit)
		c.Next()
	}
}
