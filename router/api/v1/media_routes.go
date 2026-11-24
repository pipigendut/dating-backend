package v1

import "github.com/gin-gonic/gin"

func registerMediaRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	media := v1.Group("/media")
	{
		// Before registration there is no user yet. These only accept purposes
		// whose policy allows anonymous uploads.
		media.POST("/public-uploads", h.Media.CreateUploadPublic)
		media.POST("/public-uploads/:id/complete", h.Media.CompleteUploadPublic)

		media.POST("/uploads", cfg.AuthMiddleware, h.Media.CreateUpload)
		media.POST("/uploads/:id/complete", cfg.AuthMiddleware, h.Media.CompleteUpload)
	}
}
