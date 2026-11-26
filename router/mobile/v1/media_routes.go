package v1

import "github.com/gin-gonic/gin"

func registerMediaRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	limit := cfg.RateLimiter

	media := v1.Group("/media")
	{
		// Before registration there is no user yet. These only accept purposes
		// whose policy allows anonymous uploads, and are limited per address
		// because each call reserves storage.
		anonymous := limit.For("media-public-upload")
		media.POST("/public-uploads", anonymous, h.Media.CreateUploadPublic)
		media.POST("/public-uploads/:id/complete", anonymous, h.Media.CompleteUploadPublic)

		perUser := limit.For("media-upload")
		media.POST("/uploads", cfg.AuthMiddleware, perUser, h.Media.CreateUpload)
		media.POST("/uploads/:id/complete", cfg.AuthMiddleware, perUser, h.Media.CompleteUpload)
	}
}
