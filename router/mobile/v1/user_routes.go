package v1

import (
	"time"

	"github.com/gin-gonic/gin"
)

func registerUserRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	limit := cfg.RateLimiter

	// Protected user routes
	users := v1.Group("/users")
	users.Use(cfg.AuthMiddleware)
	{
		users.GET("/profile/:id", h.User.GetProfile)
		users.PATCH("/profile", limit.PerUser("profile-update", 30, time.Minute), h.User.UpdateProfile)
		users.DELETE("/profile", limit.PerUser("account-delete", 5, time.Hour), h.User.DeleteAccount)
		// Each attempt may run the face matcher. The daily attempt limit
		// (max_limit_face_verification_per_day) counts only finished ones.
		users.POST("/verifications", limit.PerUser("verification", 10, time.Hour), h.User.SubmitVerification)
		users.GET("/verifications/latest", h.User.GetVerification)

		// Notifications
		notif := users.Group("/notifications")
		{
			notif.GET("", h.Notification.GetUserSettings)
			notif.POST("", limit.PerUser("notification-settings", 60, time.Minute), h.Notification.UpdateUserSetting)
		}
	}
}
