// Package adminrouter registers the admin dashboard API under /api/admin.
//
// Every route except sign-in requires an admin access token, and each one
// names the permission it needs, so this file is also the access map of the
// admin API.
package adminrouter

import (
	"github.com/gin-gonic/gin"
	adminhandler "github.com/pipigendut/dating-backend/internal/delivery/http/handler/admin"
	"github.com/pipigendut/dating-backend/internal/delivery/http/middleware"
	"github.com/pipigendut/dating-backend/internal/rbac"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

type Config struct {
	Handler     *adminhandler.Handler
	Auth        *adminsvc.AuthService
	RateLimiter *middleware.RateLimiter // may be nil
}

// Register mounts the admin API on r.
func Register(r *gin.Engine, cfg Config) {
	h := cfg.Handler
	limit := cfg.RateLimiter
	can := middleware.RequirePermission

	api := r.Group("/api/admin")

	// Public: signing in. Limited per address against password guessing; the
	// account itself also locks after repeated failures.
	auth := api.Group("/auth")
	auth.POST("/login", limit.For("admin-login"), h.Login)
	auth.POST("/refresh", limit.For("admin-refresh"), h.Refresh)
	auth.POST("/logout", h.Logout)
	// The second sign-in step. Each code guess also counts towards the
	// account lock.
	twoFactor := limit.For("admin-2fa")
	auth.POST("/2fa/setup", twoFactor, h.SetupTwoFactor)
	auth.POST("/2fa/activate", twoFactor, h.ActivateTwoFactor)
	auth.POST("/2fa/verify", twoFactor, h.VerifyTwoFactor)

	// Everything below requires a signed-in admin.
	secured := api.Group("")
	secured.Use(middleware.AdminAuth(cfg.Auth))
	secured.Use(limit.For("admin-api"))

	secured.GET("/auth/me", h.Me)
	// Both check a secret (the current password, a 2FA code): limited against
	// guessing it from a stolen session.
	reauth := limit.For("admin-reauth")
	secured.POST("/auth/password", reauth, h.ChangePassword)
	secured.GET("/auth/2fa", h.TwoFactorStatus)
	secured.POST("/auth/2fa/recovery-codes", reauth, h.RegenerateRecoveryCodes)
	// Your own sessions need no permission.
	secured.GET("/auth/sessions", h.ListMySessions)
	secured.DELETE("/auth/sessions/:sid", h.RevokeMySession)
	secured.POST("/auth/sessions/revoke-others", h.RevokeMyOtherSessions)
	secured.GET("/meta", h.Meta)

	secured.GET("/overview", can(rbac.DashboardView), h.Overview)

	users := secured.Group("/users")
	users.GET("", can(rbac.UsersView), h.ListUsers)
	users.GET("/:id", can(rbac.UsersView), h.GetUser)
	users.GET("/:id/blocks", can(rbac.UsersView), h.GetUserBlocks)
	users.GET("/:id/devices", can(rbac.UsersView), h.GetUserDevices)
	users.POST("/:id/devices/:deviceId/sign-out", can(rbac.UsersManage), h.SignOutUserDevice)
	users.POST("/:id/ban", can(rbac.UsersManage), h.BanUser)
	users.POST("/:id/unban", can(rbac.UsersManage), h.UnbanUser)
	users.POST("/:id/subscription", can(rbac.UsersGrant), h.GrantSubscription)
	users.POST("/:id/consumables", can(rbac.UsersGrant), h.GrantConsumable)

	verifications := secured.Group("/verifications")
	verifications.GET("", can(rbac.VerificationsView), h.ListVerifications)
	verifications.GET("/:id", can(rbac.VerificationsView), h.GetVerification)
	verifications.POST("/:id/approve", can(rbac.VerificationsReview), h.ApproveVerification)
	verifications.POST("/:id/reject", can(rbac.VerificationsReview), h.RejectVerification)
	verifications.DELETE("/:id/selfie", can(rbac.VerificationsReview), h.DeleteVerificationSelfie)

	reports := secured.Group("/reports")
	reports.GET("", can(rbac.ReportsView), h.ListReports)
	reports.GET("/:id", can(rbac.ReportsView), h.GetReport)
	reports.POST("/:id/dismiss", can(rbac.ReportsManage), h.DismissReport)
	reports.POST("/:id/action", can(rbac.ReportsManage), h.ActOnReport) // banning also needs users.manage (service)

	events := secured.Group("/events")
	events.GET("", can(rbac.EventsView), h.ListEvents)
	events.GET("/:id", can(rbac.EventsView), h.GetEvent)
	events.GET("/:id/participants", can(rbac.EventsView), h.ListEventParticipants)
	events.GET("/:id/invites", can(rbac.EventsView), h.ListEventInvites)
	events.GET("/:id/results", can(rbac.EventsView), h.ListEventResults)
	events.GET("/:id/comments", can(rbac.EventsView), h.ListEventComments)
	events.DELETE("/:id/comments/:comment_id", can(rbac.EventsManage), h.DeleteEventComment)
	events.POST("", can(rbac.EventsManage), h.CreateEvent)
	events.PUT("/:id", can(rbac.EventsManage), h.UpdateEvent)
	events.POST("/:id/publish", can(rbac.EventsManage), h.PublishEvent)
	events.POST("/:id/start", can(rbac.EventsManage), h.StartEvent)
	events.POST("/:id/end", can(rbac.EventsManage), h.EndEvent)
	events.POST("/:id/cancel", can(rbac.EventsManage), h.CancelEvent)
	events.POST("/:id/organizers", can(rbac.EventsManage), h.AddEventOrganizer)
	events.DELETE("/:id/organizers/:user_id", can(rbac.EventsManage), h.RemoveEventOrganizer)
	events.DELETE("/:id/participants/:entity_id", can(rbac.EventsManage), h.RemoveEventParticipant)

	media := secured.Group("/media")
	media.GET("", can(rbac.MediaView), h.ListMedia)
	media.DELETE("/:id", can(rbac.MediaDelete), h.DeleteMedia)
	// Admin uploads: announcement images and event covers.
	uploads := middleware.RequireAnyPermission(rbac.AnnouncementsManage, rbac.EventsManage)
	media.POST("/uploads", uploads, h.CreateUpload)
	media.POST("/uploads/:id/complete", uploads, h.CompleteUpload)

	configs := secured.Group("/configs")
	configs.GET("", can(rbac.ConfigsView), h.ListConfigs)
	configs.GET("/rate-limits", can(rbac.ConfigsView), h.ListRateLimits)
	configs.PUT("/:key", can(rbac.ConfigsManage), h.UpdateConfig)
	configs.POST("/reload", can(rbac.ConfigsManage), h.ReloadConfigs)
	configs.POST("/reset", can(rbac.ConfigsManage), h.ResetConfigs)
	configs.POST("/email/test", can(rbac.ConfigsManage), limit.For("admin-email-test"), h.SendTestEmail)

	plans := secured.Group("/plans")
	plans.GET("", can(rbac.SubscriptionsView), h.ListPlans)
	plans.GET("/:id", can(rbac.SubscriptionsView), h.GetPlan)
	plans.POST("", can(rbac.SubscriptionsManage), h.CreatePlan)
	plans.PUT("/:id", can(rbac.SubscriptionsManage), h.UpdatePlan)

	products := secured.Group("/products")
	products.GET("", can(rbac.SubscriptionsView), h.ListProducts)
	products.GET("/:id", can(rbac.SubscriptionsView), h.GetProduct)
	products.POST("", can(rbac.SubscriptionsManage), h.CreateProduct)
	products.PUT("/:id", can(rbac.SubscriptionsManage), h.UpdateProduct)
	products.DELETE("/:id", can(rbac.SubscriptionsManage), h.DeleteProduct)

	secured.GET("/subscriptions", can(rbac.SubscriptionsView), h.ListUserSubscriptions)

	payments := secured.Group("/payments")
	payments.GET("/providers", can(rbac.PaymentsView), h.ListPaymentProviders)
	payments.PUT("/providers/:id", can(rbac.PaymentsManage), h.UpdatePaymentProvider)
	payments.GET("/methods", can(rbac.PaymentsView), h.ListPaymentMethods)
	payments.PUT("/methods/:id", can(rbac.PaymentsManage), h.UpdatePaymentMethod)
	payments.PUT("/methods/:id/icon", can(rbac.PaymentsManage), h.UpdatePaymentMethodIcon)
	payments.PUT("/methods/:id/providers/:provider_id/fee", can(rbac.PaymentsManage), h.UpdateProviderFee)
	payments.GET("/orders", can(rbac.PaymentsView), h.ListOrders)
	payments.GET("/orders/export.csv", can(rbac.PaymentsView), h.ExportOrders)
	payments.GET("/orders/:id", can(rbac.PaymentsView), h.GetOrder)
	payments.GET("/report", can(rbac.PaymentsView), h.PaymentsReport)

	promotions := secured.Group("/promotions")
	promotions.GET("", can(rbac.PromotionsView), h.ListPromotions)
	promotions.GET("/:id", can(rbac.PromotionsView), h.GetPromotion)
	promotions.GET("/:id/redemptions", can(rbac.PromotionsView), h.ListPromotionRedemptions)
	promotions.POST("", can(rbac.PromotionsManage), h.CreatePromotion)
	promotions.PUT("/:id", can(rbac.PromotionsManage), h.UpdatePromotion)
	promotions.POST("/:id/codes", can(rbac.PromotionsManage), h.CreatePromoCodes)
	promotions.PATCH("/:id/codes/:codeId", can(rbac.PromotionsManage), h.UpdatePromoCode)

	announcements := secured.Group("/announcements")
	announcements.GET("", can(rbac.AnnouncementsView), h.ListAnnouncements)
	announcements.GET("/:id", can(rbac.AnnouncementsView), h.GetAnnouncement)
	announcements.POST("", can(rbac.AnnouncementsManage), h.CreateAnnouncement)
	announcements.PUT("/:id", can(rbac.AnnouncementsManage), h.UpdateAnnouncement)
	announcements.DELETE("/:id", can(rbac.AnnouncementsManage), h.DeleteAnnouncement)

	admins := secured.Group("/admins")
	admins.GET("", can(rbac.AdminsView), h.ListAdmins)
	admins.POST("", can(rbac.AdminsManage), h.CreateAdmin)
	admins.PATCH("/:id", can(rbac.AdminsManage), h.UpdateAdmin)
	admins.POST("/:id/password", can(rbac.AdminsManage), h.ResetAdminPassword)
	admins.POST("/:id/2fa/reset", can(rbac.AdminsManage), h.ResetAdminTwoFactor) // super admins only (service)
	admins.GET("/:id/sessions", can(rbac.AdminsView), h.ListAdminSessions)
	admins.DELETE("/:id/sessions/:sid", can(rbac.AdminsManage), h.RevokeAdminSession)
	admins.POST("/:id/sessions/revoke-all", can(rbac.AdminsManage), h.RevokeAllAdminSessions)

	roles := secured.Group("/roles")
	roles.GET("", can(rbac.RolesView), h.ListRoles)
	roles.POST("", can(rbac.RolesManage), h.CreateRole)
	roles.PUT("/:id", can(rbac.RolesManage), h.UpdateRole)
	roles.DELETE("/:id", can(rbac.RolesManage), h.DeleteRole)

	secured.GET("/audit-logs", can(rbac.AuditView), h.ListAuditLogs)
}
