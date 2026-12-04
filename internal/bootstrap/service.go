package bootstrap

import (
	"context"
	"os"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	adminhandler "github.com/pipigendut/dating-backend/internal/delivery/http/handler/admin"
	"github.com/pipigendut/dating-backend/internal/delivery/http/middleware"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/infra/seeds"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/payments"
	"github.com/pipigendut/dating-backend/internal/payments/midtrans"
	"github.com/pipigendut/dating-backend/internal/payments/revenuecat"
	"github.com/pipigendut/dating-backend/internal/providers/gif"
	"github.com/pipigendut/dating-backend/internal/providers/gif/klipy"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/pipigendut/dating-backend/internal/ratelimit"
	"github.com/pipigendut/dating-backend/internal/services"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
	wshub "github.com/pipigendut/dating-backend/internal/websocket/hub"
)

// Services holds all service instances
type Services struct {
	// RateLimiter lets everything through without Redis.
	RateLimiter           *middleware.RateLimiter
	User                  *services.UserService
	DataExport            *services.DataExportService
	Auth                  *services.AuthService
	Master                *services.MasterService
	Announcement          *services.AnnouncementService
	Verify                *services.VerificationService
	Chat                  services.ChatService
	Presence              services.PresenceService
	Promotion             services.PromotionService
	Entity                services.EntityService
	Group                 services.GroupService
	Subscription          services.SubscriptionService
	Swipe                 services.SwipeService
	NotificationConfig    services.NotificationConfigService
	Gif                   services.GifService
	Media                 *services.MediaService
	Notification          services.NotificationService
	Config                services.ConfigService
	Mail                  *services.MailService
	Block                 *services.BlockService
	Report                *services.ReportService
	Event                 *services.EventService
	Payments              *payments.Service
	SubscriptionReminders *services.SubscriptionReminders
}

// initConfig loads the app configs. Every one comes from the seeder; without
// them the app would run on zeros, so it does not start.
func initConfig(infra *Infrastructure, repos *Repositories) services.ConfigService {
	configSvc := services.NewConfigService(repos.Config)
	if missing := configSvc.Missing(seeds.ConfigKeys()); len(missing) > 0 {
		logging.Fatal("app configs missing, run the seeder: go run ./cmd/seed", "missing", missing)
	}
	// Changes made from the dashboard on one instance reach every instance.
	if infra.Redis != nil {
		configSvc.Sync(context.Background(), services.NewRedisConfigBus(infra.Redis), 5*time.Minute)
	}
	return configSvc
}

// initMediaService builds the service that owns every media file. New uploads
// go to the storages the media_public_storage and media_private_storage app
// configs name.
func initMediaService(infra *Infrastructure, repos *Repositories, configSvc services.ConfigService) *services.MediaService {
	// How long a signed URL for private media stays valid (default 1h).
	var signedURLTTL time.Duration
	if raw := strings.TrimSpace(os.Getenv("MEDIA_SIGNED_URL_TTL")); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil || ttl <= 0 {
			logging.Fatal("invalid MEDIA_SIGNED_URL_TTL: use a duration such as 30m or 2h", "value", raw)
		}
		signedURLTTL = ttl
	}

	return services.NewMediaService(repos.Media, infra.Storages, services.MediaConfig{
		Storages:     configSvc,
		SignedURLTTL: signedURLTTL,
	})
}

// initServices initializes all service layer implementations
func initServices(infra *Infrastructure, repos *Repositories, configSvc services.ConfigService, asynqClient *asynq.Client, chatHub *wshub.Hub, mediaSvc *services.MediaService) *Services {
	// Notification service depends on asynq client
	var notifySvc services.NotificationService
	if asynqClient != nil {
		notifySvc = services.NewNotificationService(asynqClient, repos.Redis)
	}

	promotionSvc := services.NewPromotionService(infra.DB)
	userSvc := services.NewUserService(repos.User, repos.Job, asynqClient, mediaSvc, chatHub, repos.Event)
	mailSvc := services.NewMailService(initEmailProviders(infra.AppEnv), configSvc, asynqClient)
	authSvc := services.NewAuthService(repos.User, repos.Session, repos.Device, mediaSvc, identity.NewFromEnv(repos.SignInNonce)).
		WithEmailCodes(repos.EmailCode, mailSvc, configSvc)
	masterSvc := services.NewMasterService(repos.Master)

	verifySvc := services.NewVerificationService(repos.User, repos.Verification, mediaSvc, infra.FaceVerify, infra.Redis, configSvc, notifySvc)

	// Without Redis the limits let everything through. Limits can be changed
	// from the dashboard in the rate_limits app config.
	rateLimiter := middleware.NewRateLimiter(infra.Redis)
	rateLimiter.Catalog().UseOverrides(func() string { return configSvc.Raw(ratelimit.ConfigKey) })
	subscriptionService := services.NewSubscriptionService(repos.Subscription, repos.User, repos.Redis, configSvc, repos.Entity)
	chatSvc := services.NewChatService(repos.Chat, repos.User, repos.Swipe, repos.Redis, notifySvc, chatHub, mediaSvc, rateLimiter, subscriptionService)

	entitySvc := services.NewEntityService(repos.Entity, repos.User)
	groupSvc := services.NewGroupService(repos.Group, repos.Entity, repos.User)

	swipeSvc := services.NewSwipeService(infra.DB, configSvc, chatSvc, subscriptionService, notifySvc, repos.Swipe, repos.User, repos.Entity, repos.Group, mediaSvc)
	notifConfigSvc := services.NewNotificationConfigService(repos.Notification)

	// Gif Service Setup
	klipyAPIKey := os.Getenv("KLIPY_API_KEY")
	klipyShowAds := os.Getenv("KLIPY_SHOW_ADS") == "true"
	gifProviderName := os.Getenv("GIF_PROVIDER")

	var gifProvider gif.Provider
	if gifProviderName == "klipy" {
		gifProvider = klipy.NewKlipyProvider(klipyAPIKey, klipyShowAds)
	}

	gifSvc := services.NewGifService(gifProvider)

	blockSvc := services.NewBlockService(repos.Block, repos.Entity, chatSvc)
	reportSvc := services.NewReportService(repos.Report, repos.Entity, blockSvc).WithEvents(repos.Event, repos.User)

	return &Services{
		RateLimiter:           rateLimiter,
		User:                  userSvc,
		DataExport:            services.NewDataExportService(infra.DB, repos.User, repos.Device, repos.Notification, mediaSvc),
		Auth:                  authSvc,
		Master:                masterSvc,
		Announcement:          services.NewAnnouncementService(repos.Announcement),
		Verify:                verifySvc,
		Chat:                  chatSvc,
		Presence:              services.NewPresenceService(repos.Presence, repos.Redis, chatSvc),
		Promotion:             promotionSvc,
		Entity:                entitySvc,
		Group:                 groupSvc,
		Subscription:          subscriptionService,
		Swipe:                 swipeSvc,
		NotificationConfig:    notifConfigSvc,
		Gif:                   gifSvc,
		Media:                 mediaSvc,
		Notification:          notifySvc,
		Config:                configSvc,
		Mail:                  mailSvc,
		Block:                 blockSvc,
		Report:                reportSvc,
		Event:                 services.NewEventService(repos.Event, repos.User, repos.Block, reportSvc, notifySvc, configSvc),
		Payments:              payments.NewService(infra.DB, initPaymentProviders()),
		SubscriptionReminders: services.NewSubscriptionReminders(infra.DB, notifySvc, mailSvc),
	}
}

// initPaymentProviders registers the payment provider adapters whose
// credentials are set in the environment. Providers without one stay listed
// in the dashboard as not configured and cannot be switched on.
func initPaymentProviders() *payments.Registry {
	registry := payments.NewRegistry()
	if key := os.Getenv("MIDTRANS_SERVER_KEY"); key != "" {
		env := entities.PaymentEnvironment(os.Getenv("MIDTRANS_ENVIRONMENT"))
		gateway, err := midtrans.New(midtrans.Config{
			ServerKey:    key,
			SignatureKey: os.Getenv("MIDTRANS_SIGNATURE_KEY"),
			Environment:  env,
		})
		if err != nil {
			logging.Fatal("refusing to start", "error", err)
		}
		registry.AddGateway(gateway, env)
	}
	if auth := os.Getenv("REVENUECAT_WEBHOOK_AUTH"); auth != "" {
		store, err := revenuecat.New(auth)
		if err != nil {
			logging.Fatal("refusing to start", "error", err)
		}
		registry.AddStore(store)
	}
	return registry
}

// initAdmin builds the admin dashboard API: its services and handler.
func initAdmin(infra *Infrastructure, repos *Repositories, svcs *Services, chatHub *wshub.Hub) (*adminhandler.Handler, *adminsvc.AuthService) {
	auditor := adminsvc.NewAuditor(repos.Audit)
	authSvc := adminsvc.NewAuthService(repos.Admin, auditor)
	usersSvc := adminsvc.NewUserService(repos.Backoffice, repos.Catalog, repos.Session, repos.Device, chatHub, auditor)

	handler := adminhandler.New(adminhandler.Services{
		Auth:          authSvc,
		Accounts:      adminsvc.NewAccountService(repos.Admin, repos.Role, authSvc, auditor),
		Users:         usersSvc,
		Events:        adminsvc.NewEventService(repos.Event, usersSvc, svcs.Media, svcs.Event, auditor),
		Reports:       adminsvc.NewReportService(repos.Report, usersSvc, svcs.Notification, auditor),
		Verifications: adminsvc.NewVerificationService(svcs.Verify, auditor),
		Media:         adminsvc.NewMediaService(repos.Backoffice, svcs.Media, auditor),
		Configs:       adminsvc.NewConfigService(svcs.Config, func() error { return seeds.SeedMasterData(infra.DB) }, auditor).WithRateLimits(svcs.RateLimiter.Catalog()).WithEmail(svcs.Mail).WithStorages(svcs.Media.StorageNames),
		Catalog:       adminsvc.NewCatalogService(repos.Catalog, repos.Backoffice, auditor),
		Payments:      adminsvc.NewPaymentService(svcs.Payments, svcs.Media, auditor),
		Promotions:    adminsvc.NewPromotionService(repos.Promotion, repos.Catalog, auditor),
		Announcements: adminsvc.NewAnnouncementService(repos.Announcement, svcs.Media, auditor),
		Stats:         adminsvc.NewStatsService(repos.Backoffice, svcs.Verify),
		Auditor:       auditor,
	})
	return handler, authSvc
}
