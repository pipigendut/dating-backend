package bootstrap

import (
	"log"
	"os"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	adminhandler "github.com/pipigendut/dating-backend/internal/delivery/http/handler/admin"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/infra/seeds"
	"github.com/pipigendut/dating-backend/internal/providers/gif"
	"github.com/pipigendut/dating-backend/internal/providers/gif/klipy"
	"github.com/pipigendut/dating-backend/internal/services"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
	wshub "github.com/pipigendut/dating-backend/internal/websocket/hub"
)

// Services holds all service instances
type Services struct {
	User               *services.UserService
	Auth               *services.AuthService
	Master             *services.MasterService
	Ad                 services.AdvertisementService
	Verify             *services.VerificationService
	Chat               services.ChatService
	Entity             services.EntityService
	Group              services.GroupService
	Subscription       services.SubscriptionService
	Swipe              services.SwipeService
	NotificationConfig services.NotificationConfigService
	Gif                services.GifService
	Media              *services.MediaService
	Notification       services.NotificationService
	Config             services.ConfigService
}

// initServices initializes all service layer implementations
// initMediaService builds the service that owns every media file. New public
// and private uploads go to the storages named by MEDIA_PUBLIC_STORAGE and
// MEDIA_PRIVATE_STORAGE; with a single configured storage both default to it.
func initMediaService(infra *Infrastructure, repos *Repositories) *services.MediaService {
	publicStorage := strings.ToLower(strings.TrimSpace(os.Getenv("MEDIA_PUBLIC_STORAGE")))
	privateStorage := strings.ToLower(strings.TrimSpace(os.Getenv("MEDIA_PRIVATE_STORAGE")))
	if names := infra.Storages.Names(); len(names) == 1 {
		if publicStorage == "" {
			publicStorage = names[0]
		}
		if privateStorage == "" {
			privateStorage = names[0]
		}
	}
	// How long a signed URL for private media stays valid (default 1h).
	var signedURLTTL time.Duration
	if raw := strings.TrimSpace(os.Getenv("MEDIA_SIGNED_URL_TTL")); raw != "" {
		ttl, err := time.ParseDuration(raw)
		if err != nil || ttl <= 0 {
			log.Fatalf("Invalid MEDIA_SIGNED_URL_TTL %q: use a duration such as 30m or 2h", raw)
		}
		signedURLTTL = ttl
	}

	return services.NewMediaService(repos.Media, infra.Storages, services.MediaConfig{
		PublicStorage:  publicStorage,
		PrivateStorage: privateStorage,
		SignedURLTTL:   signedURLTTL,
	})
}

func initServices(infra *Infrastructure, repos *Repositories, asynqClient *asynq.Client, chatHub *wshub.Hub, mediaSvc *services.MediaService) *Services {
	configSvc := services.NewConfigService(repos.Config)

	// Notification service depends on asynq client
	var notifySvc services.NotificationService
	if asynqClient != nil {
		notifySvc = services.NewNotificationService(asynqClient, repos.Redis)
	}

	promotionSvc := services.NewPromotionService(repos.Subscription, repos.User, configSvc)
	userSvc := services.NewUserService(repos.User, repos.Job, repos.Session, asynqClient, mediaSvc, chatHub)
	authSvc := services.NewAuthService(repos.User, repos.Session, repos.Entity, mediaSvc, promotionSvc)
	masterSvc := services.NewMasterService(repos.Master)
	adSvc := services.NewAdvertisementService(repos.Ad)

	verifySvc := services.NewVerificationService(repos.User, repos.Verification, mediaSvc, infra.FaceVerify, infra.Redis, configSvc, notifySvc)
	// Automatic verification needs a working provider (for onnx: the model and
	// the runtime library), so stop here rather than fail on the first selfie.
	// Manual mode never uses it; if an admin switches to auto later, it loads on
	// the first automatic verification.
	if verifySvc.Mode() == entities.VerificationModeAuto {
		if err := infra.FaceVerify.Load(); err != nil {
			log.Fatalf("face_verification_mode is auto but the face verification provider failed to load: %v", err)
		}
	} else {
		log.Printf("face_verification_mode is manual: face verification provider not loaded")
	}

	chatSvc := services.NewChatService(repos.Chat, repos.User, repos.Swipe, repos.Redis, notifySvc, chatHub, mediaSvc)

	entitySvc := services.NewEntityService(repos.Entity, repos.User)
	groupSvc := services.NewGroupService(repos.Group, repos.Entity, repos.User)

	subscriptionService := services.NewSubscriptionService(repos.Subscription, repos.User, repos.Redis, configSvc, repos.Entity)
	swipeSvc := services.NewSwipeService(infra.DB, configSvc, chatSvc, subscriptionService, notifySvc, repos.Swipe, repos.User, repos.Entity, repos.Group)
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

	return &Services{
		User:               userSvc,
		Auth:               authSvc,
		Master:             masterSvc,
		Ad:                 adSvc,
		Verify:             verifySvc,
		Chat:               chatSvc,
		Entity:             entitySvc,
		Group:              groupSvc,
		Subscription:       subscriptionService,
		Swipe:              swipeSvc,
		NotificationConfig: notifConfigSvc,
		Gif:                gifSvc,
		Media:              mediaSvc,
		Notification:       notifySvc,
		Config:             configSvc,
	}
}

// initAdmin builds the admin dashboard API: its services and handler.
func initAdmin(infra *Infrastructure, repos *Repositories, svcs *Services, chatHub *wshub.Hub) (*adminhandler.Handler, *adminsvc.AuthService) {
	auditor := adminsvc.NewAuditor(repos.Audit)
	authSvc := adminsvc.NewAuthService(repos.Admin, auditor)

	handler := adminhandler.New(adminhandler.Services{
		Auth:          authSvc,
		Accounts:      adminsvc.NewAccountService(repos.Admin, repos.Role, authSvc, auditor),
		Users:         adminsvc.NewUserService(repos.Backoffice, repos.Catalog, repos.Session, chatHub, auditor),
		Verifications: adminsvc.NewVerificationService(svcs.Verify, auditor),
		Media:         adminsvc.NewMediaService(repos.Backoffice, svcs.Media, auditor),
		Configs:       adminsvc.NewConfigService(svcs.Config, func() error { return seeds.SeedMasterData(infra.DB) }, auditor),
		Catalog:       adminsvc.NewCatalogService(repos.Catalog, repos.Backoffice, auditor),
		Ads:           adminsvc.NewAdService(repos.Ad, svcs.Media, auditor),
		Stats:         adminsvc.NewStatsService(repos.Backoffice, svcs.Verify),
		Auditor:       auditor,
	})
	return handler, authSvc
}
