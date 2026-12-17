package user

import "github.com/gin-gonic/gin"

// RegisterRoutes requires a signed-in active account for user CRUD.
func RegisterRoutes(router gin.IRouter, h *Handler, authenticate gin.HandlerFunc) {
	group := router.Group("/users", authenticate)
	group.POST("", h.CreateUser)
	group.GET("", h.ListUsers)
	group.GET("/:id", h.GetUserByID)
	group.PATCH("/:id", h.UpdateUser)
	group.DELETE("/:id", h.DeleteUser)
}
