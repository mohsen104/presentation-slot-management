package file

import "github.com/gin-gonic/gin"

// RegisterRoutes requires an active account; services enforce file ownership.
func RegisterRoutes(router gin.IRouter, h *Handler, authenticate gin.HandlerFunc) {
	group := router.Group("/files", authenticate)
	group.POST("", h.Upload)
	group.GET("", h.List)
	group.GET("/usage", h.Usage)
	group.GET("/:id", h.Get)
	group.PATCH("/:id", h.Update)
	group.GET("/:id/download", h.Download)
	group.DELETE("/:id", h.Delete)
}
