package v1

import "github.com/gin-gonic/gin"

func registerReportRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	reports := v1.Group("/reports")
	reports.Use(cfg.AuthMiddleware)
	{
		// Generous for real use, tight enough that reporting cannot flood
		// the moderation queue.
		reports.POST("", cfg.RateLimiter.For("report"), h.Report.Report)
		reports.GET("/recent-chats", h.Report.RecentEndedChats)
	}
}
