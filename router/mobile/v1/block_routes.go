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
		// Blocking and unblocking share one allowance, so toggling cannot be
		// used to flood the other side with changes.
		block := cfg.RateLimiter.PerUser("block", 30, time.Minute)
		blocks.POST("", block, h.Block.Block)
		blocks.DELETE("/:entity_id", block, h.Block.Unblock)
	}
}
