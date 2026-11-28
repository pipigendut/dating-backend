package v1

import "github.com/gin-gonic/gin"

func registerMonetizationRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	mon := v1.Group("/monetization")
	{
		// These endpoints use Basic Auth (Basic Token)
		mon.GET("/plans", cfg.BasicAuthMiddleware, h.Monetization.GetPlans)
		mon.GET("/consumables", cfg.BasicAuthMiddleware, h.Monetization.GetConsumableItems)

		// Plans and packs are bought only through a verified payment (none yet);
		// until then they are given from the dashboard (users.grant).
		mon.GET("/status", cfg.AuthMiddleware, h.Monetization.GetStatus)
	}

	boosts := v1.Group("/boosts")
	boosts.Use(cfg.AuthMiddleware)
	{
		boosts.GET("/availability", h.Monetization.GetBoostAvailability)
		boosts.POST("/activate", cfg.RateLimiter.For("purchase"), h.Monetization.ActivateBoost)
	}
}
