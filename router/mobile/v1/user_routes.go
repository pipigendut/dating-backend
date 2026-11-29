package v1

import "github.com/gin-gonic/gin"

func registerUserRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	limit := cfg.RateLimiter

	// Protected user routes
	users := v1.Group("/users")
	users.Use(cfg.AuthMiddleware)
	{
		users.GET("/profile", h.User.GetMyProfile)
		users.GET("/profile/:id", h.User.GetProfile)
		users.PATCH("/profile", limit.For("profile-update"), h.User.UpdateProfile)
		users.DELETE("/profile", limit.For("account-delete"), h.User.DeleteAccount)
		// Download my data: everything held about the user, in one file.
		users.GET("/me/export", limit.For("data-export"), h.DataExport.Export)
		// Each attempt may run the face matcher. The daily attempt limit
		// (max_limit_face_verification_per_day) counts only finished ones.
		users.POST("/verifications", limit.For("verification"), h.User.SubmitVerification)
		users.GET("/verifications/latest", h.User.GetVerification)

		// Notifications
		notif := users.Group("/notifications")
		{
			notif.GET("", h.Notification.GetUserSettings)
			notif.POST("", limit.For("notification-settings"), h.Notification.UpdateUserSetting)
		}

		// The ways the user signs in: password, and Google or Apple connected here.
		users.GET("/sign-in-methods", h.Auth.ListSignInMethods)
		users.POST("/sign-in-methods/:provider", limit.For("sign-in-methods"), h.Auth.LinkSignInMethod)
		users.DELETE("/sign-in-methods/:provider", limit.For("sign-in-methods"), h.Auth.UnlinkSignInMethod)

		// Whether the people the user chats with see when they are active.
		users.GET("/active-status", h.Presence.GetActiveStatus)
		users.PUT("/active-status", limit.For("active-status"), h.Presence.SetActiveStatus)
	}
}
