package v1

import "github.com/gin-gonic/gin"

func registerPaymentRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	pay := v1.Group("/payments")
	{
		pay.GET("/methods", cfg.AuthMiddleware, h.Payment.ListMethods)
		pay.GET("/quote", cfg.AuthMiddleware, h.Payment.GetQuote)
		pay.POST("/orders", cfg.AuthMiddleware, cfg.RateLimiter.For("purchase"), h.Payment.CreateOrder)
		pay.GET("/orders", cfg.AuthMiddleware, h.Payment.ListOrders)
		pay.GET("/orders/:id", cfg.AuthMiddleware, h.Payment.GetOrder)
	}
}

// registerPaymentWebhookRoutes registers what the providers call: no login,
// the adapter verifies each notification.
func registerPaymentWebhookRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	v1.POST("/payments/webhooks/:provider", cfg.RateLimiter.For("payment-webhook"), h.Payment.Webhook)
}
