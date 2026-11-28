package v1

import "github.com/gin-gonic/gin"

func registerDeviceRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	devices := v1.Group("/devices")
	devices.Use(cfg.AuthMiddleware)
	// The app sets its push token on start and when the token changes.
	devices.Use(cfg.RateLimiter.For("device"))
	{
		devices.PUT("/push-token", h.Device.SetPushToken)
		devices.DELETE("/push-token", h.Device.ClearPushToken)
	}
}
