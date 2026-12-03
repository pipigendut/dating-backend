package v1

import (
	"github.com/gin-gonic/gin"
	handlerv1 "github.com/pipigendut/dating-backend/internal/delivery/http/handler/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/delivery/http/middleware"
	"github.com/pipigendut/dating-backend/internal/services"
	wshub "github.com/pipigendut/dating-backend/internal/websocket/hub"
)

type Handlers struct {
	Auth         *handlerv1.AuthHandler
	User         *handlerv1.UserHandler
	DataExport   *handlerv1.DataExportHandler
	Notification *handlerv1.NotificationHandler
	Presence     *handlerv1.PresenceHandler
	Promotion    *handlerv1.PromotionHandler
	Announcement *handlerv1.AnnouncementHandler
	Master       *handlerv1.MasterHandler
	Monetization *handlerv1.MonetizationHandler
	Payment      *handlerv1.PaymentHandler
	Swipe        *handlerv1.SwipeHandler
	Chat         *handlerv1.ChatHandler
	Gif          *handlerv1.GifHandler
	Entity       *handlerv1.EntityHandler
	Group        *handlerv1.GroupHandler
	Device       *handlerv1.DeviceHandler
	Media        *handlerv1.MediaHandler
	Block        *handlerv1.BlockHandler
	Report       *handlerv1.ReportHandler
	Event        *handlerv1.EventHandler
	Page         *handlerv1.PageHandler
}

type RouterConfig struct {
	AppEnv              string
	ChatHub             *wshub.Hub
	ChatService         services.ChatService
	Presence            services.PresenceService
	AuthMiddleware      gin.HandlerFunc
	BasicAuthMiddleware gin.HandlerFunc
	// MinAppVersion turns away app builds below the minimum version
	// (middleware.MinAppVersion).
	MinAppVersion gin.HandlerFunc
	// RateLimiter may be nil (no Redis); its methods then return pass-through middleware.
	RateLimiter *middleware.RateLimiter
	// Turnstile asks for a Cloudflare Turnstile token (middleware.RequireTurnstile).
	Turnstile gin.HandlerFunc
}

func RegisterRoutes(r *gin.Engine, h *Handlers, cfg RouterConfig) {
	v1 := r.Group("/api/v1")

	// Not called by the app: payment providers and the web app's build.
	registerPaymentWebhookRoutes(v1, h, cfg)
	registerPageRoutes(v1, h, cfg)

	// Everything the app calls, the WebSocket too, first turns away builds
	// that must update.
	app := v1.Group("", cfg.MinAppVersion)

	// Every signed-in request also counts towards a per-user baseline, well
	// above what the app does, against scripts scraping or hammering the API.
	// It is per user, not per address: many phones share a carrier's address.
	cfg.AuthMiddleware = middleware.Then(cfg.AuthMiddleware, cfg.RateLimiter.For("api"))

	registerAuthRoutes(app, h, cfg)
	registerMasterRoutes(app, h, cfg)
	registerUserRoutes(app, h, cfg)
	registerMonetizationRoutes(app, h, cfg)
	registerPaymentRoutes(app, h, cfg)
	registerSwipeRoutes(app, h, cfg)
	registerChatRoutes(app, h, cfg)
	registerEntityRoutes(app, h, cfg)
	registerGroupRoutes(app, h, cfg)
	registerDeviceRoutes(app, h, cfg)
	registerMediaRoutes(app, h, cfg)
	registerBlockRoutes(app, h, cfg)
	registerReportRoutes(app, h, cfg)
	registerEventRoutes(app, h, cfg)
	registerPromotionRoutes(app, h, cfg)
	registerAnnouncementRoutes(app, h, cfg)
}
