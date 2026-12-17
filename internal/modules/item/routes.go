package item

import "github.com/gin-gonic/gin"

// RegisterRoutes mounts the public sample CRUD. Add project access policies here.
func RegisterRoutes(router gin.IRouter, h *Handler) {
	group := router.Group("/items")
	group.POST("", h.Create)
	group.GET("", h.List)
	group.GET("/:id", h.Get)
	group.PATCH("/:id", h.Update)
	group.DELETE("/:id", h.Delete)
}
