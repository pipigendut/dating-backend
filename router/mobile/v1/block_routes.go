package v1

import (
	"time"

	"github.com/gin-gonic/gin"
)

func registerBlockRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	blocks := v1.Group("/blocks")
	blocks.Use(cfg.AuthMiddleware)
	{
		blocks.GET("", h.Block.ListBlocked)
		blocks.POST("", cfg.RateLimiter.PerUser("block", 30, time.Minute), h.Block.Block)
		blocks.DELETE("/:entity_id", h.Block.Unblock)
	}
}
