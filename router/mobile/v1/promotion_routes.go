package v1

import "github.com/gin-gonic/gin"

func registerPromotionRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	promotions := v1.Group("/promotions")
	promotions.Use(cfg.AuthMiddleware)
	{
		promotions.POST("/redeem", cfg.RateLimiter.For("promo-redeem"), cfg.RateLimiter.For("promo-redeem-ip"), h.Promotion.RedeemCode)
	}
}
