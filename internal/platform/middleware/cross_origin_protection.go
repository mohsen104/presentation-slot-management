package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/yourorg/presentation-slot-management/pkg/response"
)

// CrossOriginProtection trusts explicitly configured frontend origins.
// Wildcard CORS is not a blanket CSRF exemption for unsafe browser requests.
func CrossOriginProtection(origins []string) gin.HandlerFunc {
	cop := http.NewCrossOriginProtection()
	for _, origin := range origins {
		if origin != "*" {
			if err := cop.AddTrustedOrigin(origin); err != nil {
				panic(err)
			}
		}
	}
	return func(c *gin.Context) {
		if err := cop.Check(c.Request); err != nil {
			c.AbortWithStatusJSON(http.StatusForbidden, response.Envelope{Message: "cross-origin request rejected"})
			return
		}
		c.Next()
	}
}
