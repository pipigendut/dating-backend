package v1

import (
	"time"

	"github.com/gin-gonic/gin"
)

func registerSwipeRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	swipe := v1.Group("/swipe")
	swipe.Use(cfg.AuthMiddleware)
	{
		swipe.GET("/candidates", h.Swipe.GetCandidates)
		// Faster than a person can swipe: a script, not a user.
		swipe.POST("/", cfg.RateLimiter.PerUser("swipe", 60, time.Minute), h.Swipe.Swipe)
		swipe.GET("/likes", h.Swipe.GetIncomingLikes)
		swipe.GET("/likes/sent", h.Swipe.GetLikesSent)
		unmatch := cfg.RateLimiter.PerUser("unmatch", 30, time.Minute)
		swipe.POST("/unmatch/:entity_id", unmatch, h.Swipe.Unmatch)
		swipe.DELETE("/unlike/:entity_id", unmatch, h.Swipe.Unlike)
		swipe.GET("/likes/count", h.Swipe.GetLikesCount)
	}
}
