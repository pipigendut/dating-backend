package v1

import (
	"time"

	"github.com/gin-gonic/gin"
)

func registerAuthRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	// These routes are open to anyone, so they are limited per client address
	// to slow down password guessing, account enumeration and signup spam.
	// The limits are generous because many users can share one address.
	limit := cfg.RateLimiter

	authGroup := v1.Group("/auth")
	{
		authGroup.POST("/check-email", limit.PerIP("auth-check-email", 30, time.Minute), h.Auth.CheckEmail)
		authGroup.POST("/register", limit.PerIP("auth-register", 10, time.Minute), h.Auth.Register)
		authGroup.POST("/login", limit.PerIP("auth-login", 20, time.Minute), h.Auth.Login)
		authGroup.POST("/google", limit.PerIP("auth-google", 20, time.Minute), h.Auth.GoogleLogin)
		authGroup.POST("/refresh", limit.PerIP("auth-refresh", 60, time.Minute), h.Auth.Refresh)

		// Logout requires auth
		authGroup.POST("/logout", cfg.AuthMiddleware, h.Auth.Logout)
	}
}
