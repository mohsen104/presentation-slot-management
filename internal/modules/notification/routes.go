package notification

import "github.com/gin-gonic/gin"

func RegisterRoutes(api gin.IRouter, h *Handler, authenticate gin.HandlerFunc, adminEnabled bool) {
	g := api.Group("/notifications", authenticate)
	g.GET("", h.List)
	g.GET("/stream", h.Stream)
	g.GET("/unread-count", h.Count)
	g.PATCH("/read", h.ReadMany)
	g.PATCH("/read-all", h.ReadAll)
	g.DELETE("", h.DeleteAll)
	g.GET("/:id", h.Get)
	g.PATCH("/:id/read", h.Read)
	g.PATCH("/:id/unread", h.Unread)
	g.DELETE("/:id", h.Delete)
	if adminEnabled {
		a := api.Group("/admin/notifications", authenticate, h.RequireAdmin())
		a.POST("", h.Send)
		a.GET("", h.History)
		a.GET("/:id", h.HistoryGet)
		a.GET("/:id/recipients", h.Recipients)
	}
}
