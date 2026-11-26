package v1

import "github.com/gin-gonic/gin"

func registerDeviceRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	devices := v1.Group("/devices")
	devices.Use(cfg.AuthMiddleware)
	// The app registers on start and on token refresh: a handful per hour.
	devices.Use(cfg.RateLimiter.For("device"))
	{
		devices.POST("/register", h.Device.RegisterDevice)
		devices.PATCH("/fcm-token", h.Device.UpdateFCMToken)
		devices.POST("/deactivate", h.Device.DeactivateDevice)
	}
}
