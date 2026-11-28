package v1

import "github.com/gin-gonic/gin"

func registerAuthRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	// These routes are open to anyone, so they are limited per client address
	// to slow down password guessing, account enumeration and signup spam.
	// The limits are generous because many users can share one address.
	limit := cfg.RateLimiter

	authGroup := v1.Group("/auth")
	{
		authGroup.POST("/check-email", limit.For("auth-check-email"), h.Auth.CheckEmail)
		authGroup.POST("/register", limit.For("auth-register"), h.Auth.Register)
		authGroup.POST("/login", limit.For("auth-login"), h.Auth.Login)
		authGroup.POST("/google", limit.For("auth-google"), h.Auth.GoogleLogin)
		authGroup.POST("/refresh", limit.For("auth-refresh"), h.Auth.Refresh)

		// Logout requires auth
		authGroup.POST("/logout", cfg.AuthMiddleware, h.Auth.Logout)
		authGroup.POST("/logout-all", cfg.AuthMiddleware, h.Auth.LogoutAll)
	}
}
