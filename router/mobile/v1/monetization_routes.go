package v1

import "github.com/gin-gonic/gin"

func registerMonetizationRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	// The catalog is shown before signing in too.
	v1.GET("/products", cfg.BasicAuthMiddleware, h.Monetization.GetProducts)

	// Plans and packs are given only by a verified payment (registerPaymentRoutes)
	// or from the dashboard (users.grant).
	mon := v1.Group("/monetization")
	{
		mon.GET("/status", cfg.AuthMiddleware, h.Monetization.GetStatus)
	}

	boosts := v1.Group("/boosts")
	boosts.Use(cfg.AuthMiddleware)
	{
		boosts.GET("/availability", h.Monetization.GetBoostAvailability)
		boosts.POST("/activate", cfg.RateLimiter.For("purchase"), h.Monetization.ActivateBoost)
	}
}
