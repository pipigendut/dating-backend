package v1

import "github.com/gin-gonic/gin"

func registerSwipeRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	swipe := v1.Group("/swipe")
	swipe.Use(cfg.AuthMiddleware)
	{
		swipe.GET("/candidates", h.Swipe.GetCandidates)
		// Faster than a person can swipe: a script, not a user.
		swipe.POST("/", cfg.RateLimiter.For("swipe"), h.Swipe.Swipe)
		swipe.POST("/rewind", cfg.RateLimiter.For("swipe-rewind"), h.Swipe.RewindSwipe)
		swipe.GET("/likes", h.Swipe.GetIncomingLikes)
		swipe.GET("/likes/sent", h.Swipe.GetLikesSent)
		unmatch := cfg.RateLimiter.For("unmatch")
		swipe.POST("/unmatch/:entity_id", unmatch, h.Swipe.Unmatch)
		swipe.DELETE("/unlike/:entity_id", unmatch, h.Swipe.Unlike)
		swipe.GET("/likes/count", h.Swipe.GetLikesCount)
	}
}
