package v1

import "github.com/gin-gonic/gin"

func registerUserRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	// Protected user routes
	users := v1.Group("/users")
	users.Use(cfg.AuthMiddleware)
	{
		users.GET("/profile/:id", h.User.GetProfile)
		users.PATCH("/profile", h.User.UpdateProfile)
		users.DELETE("/profile", h.User.DeleteAccount)
		users.POST("/verifications", h.User.SubmitVerification)
		users.GET("/verifications/latest", h.User.GetVerification)

		// Notifications
		notif := users.Group("/notifications")
		{
			notif.GET("", h.Notification.GetUserSettings)
			notif.POST("", h.Notification.UpdateUserSetting)
		}
	}
}
