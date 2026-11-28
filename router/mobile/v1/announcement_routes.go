package v1

import "github.com/gin-gonic/gin"

func registerAnnouncementRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	announcements := v1.Group("/announcements")
	announcements.Use(cfg.AuthMiddleware)
	{
		announcements.GET("", cfg.RateLimiter.For("announcements"), h.Announcement.ListAnnouncements)
		announcements.POST("/:id/seen", cfg.RateLimiter.For("announcement-seen"), h.Announcement.MarkAnnouncementSeen)
	}
}
