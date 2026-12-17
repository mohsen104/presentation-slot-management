package auth

import "github.com/gin-gonic/gin"

// RegisterRoutes mounts the public and authenticated auth endpoints on
// the given API group. authMiddleware validates the bearer access token;
// loginLimiter and registerLimiter are per-endpoint Redis rate limiters.
func RegisterRoutes(
	router gin.IRouter,
	h *Handler,
	authMiddleware, loginLimiter, registerLimiter gin.HandlerFunc,
) {
	group := router.Group("/auth")

	group.POST("/register", registerLimiter, h.Register)
	group.POST("/login", loginLimiter, h.Login)
	group.POST("/refresh", h.Refresh)
	group.POST("/logout", authMiddleware, h.Logout)
	group.POST("/logout-all", authMiddleware, h.LogoutAll)

	router.GET("/me", authMiddleware, h.Profile)
}
