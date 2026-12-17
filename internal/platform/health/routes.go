package health

import "github.com/gin-gonic/gin"

// RegisterRoutes mounts the health, readiness, and liveness endpoints on
// the given router group. These are intentionally unversioned and
// unauthenticated as they are consumed by infrastructure tooling.
func RegisterRoutes(router gin.IRouter, h *Handler) {
	router.GET("/health", h.Health)
	router.GET("/ready", h.Ready)
	router.GET("/live", h.Live)
}
