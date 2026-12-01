package bootstrap

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/delivery/http/middleware"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/payments"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
	"github.com/pipigendut/dating-backend/internal/weblinks"
	wshub "github.com/pipigendut/dating-backend/internal/websocket/hub"
	"github.com/pipigendut/dating-backend/pkg/auth"
	"github.com/pipigendut/dating-backend/router"
	adminrouter "github.com/pipigendut/dating-backend/router/admin"
	v1 "github.com/pipigendut/dating-backend/router/mobile/v1"
)

// App manages the lifecycle of the application
type App struct {
	HttpEngine  *gin.Engine
	HttpServer  *http.Server
	AsynqServer *asynq.Server
	AsynqClient *asynq.Client
	WSManager   *wshub.Manager
	ChatHub     *wshub.Hub
	Infra       *Infrastructure
}

// NewApp orchestrates the initialization of all application layers
func NewApp() *App {
	infra := initInfra()
	repos := initRepositories(infra)

	// WebSocket Manager initialization (handles Hub and background loops)
	wsManager := wshub.NewManager(infra.Redis)
	chatHub := wsManager.GetChatHub()

	// Background worker setup
	configSvc := initConfig(infra, repos)
	mediaSvc := initMediaService(infra, repos, configSvc)
	asynqClient, asynqServer, jobRouter := initWorkers(infra, repos)
	go purgeAbandonedMedia(mediaSvc)
	go purgeEndedChats(repos.Chat)

	// Services and Handlers
	svcs := initServices(infra, repos, configSvc, asynqClient, chatHub, mediaSvc)
	if jobRouter != nil {
		// Registered once the service exists; the queue already runs, and a
		// task that came first is retried.
		jobRouter.Mux().HandleFunc(services.TaskTypeEmailSend, svcs.Mail.HandleSendTask)
	}
	handlersV1 := initHandlersV1(infra, repos, svcs)
	go expirePendingOrders(svcs.Payments)
	go remindEndingSubscriptions(svcs.SubscriptionReminders)

	if err := auth.ValidateConfig(infra.AppEnv); err != nil {
		log.Fatalf("Refusing to start: %v", err)
	}
	if err := auth.ValidateAdminConfig(infra.AppEnv); err != nil {
		log.Fatalf("Refusing to start: %v", err)
	}
	if err := weblinks.Validate(); err != nil {
		log.Fatalf("Refusing to start: %v", err)
	}
	adminHandler, adminAuth := initAdmin(infra, repos, svcs, chatHub)

	if !infra.Development {
		gin.SetMode(gin.ReleaseMode)
	}
	r := gin.New()
	r.Use(gin.LoggerWithFormatter(accessLog), gin.Recovery())
	// The web app is served from its own origin.
	r.Use(middleware.CORS())
	configureTrustedProxies(r)

	// Middleware setup
	authMiddleware := middleware.AuthMiddleware()

	// Basic Auth Middleware for public-ish endpoints
	basicAuthUser, basicAuthPass := basicAuthCredentials(infra.AppEnv)
	basicAuthMiddleware := middleware.BasicAuthMiddleware(basicAuthUser, basicAuthPass)

	rateLimiter := svcs.RateLimiter

	// Setup Global and Versioned Router
	router.SetupRouter(r, &router.GlobalHandlers{
		V1: handlersV1,
	}, router.GlobalConfig{
		AuthMiddleware: authMiddleware,
		V1Config: v1.RouterConfig{
			AppEnv:      infra.AppEnv,
			ChatHub:     chatHub,
			ChatService: svcs.Chat,
			Presence:    svcs.Presence,
			// Signed-in requests also keep their device's last seen up to date.
			AuthMiddleware:      middleware.Then(authMiddleware, middleware.DeviceSeen(repos.Device, middleware.RedisSeenGate{Client: infra.Redis})),
			BasicAuthMiddleware: basicAuthMiddleware,
			MinAppVersion:       middleware.MinAppVersion(svcs.Config),
			RateLimiter:         rateLimiter,
		},
	})

	// Admin dashboard API (/api/admin)
	adminrouter.Register(r, adminrouter.Config{Handler: adminHandler, Auth: adminAuth, RateLimiter: rateLimiter})

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	// Bound how long a client may take, so slow or stalled connections cannot
	// pile up. WebSocket connections are unaffected: the upgrade clears these
	// deadlines and the socket manages its own.
	srv := &http.Server{
		Addr:              ":" + port,
		Handler:           r,
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second, // includes request bodies such as the verification selfie
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	return &App{
		HttpEngine:  r,
		HttpServer:  srv,
		AsynqServer: asynqServer,
		AsynqClient: asynqClient,
		WSManager:   wsManager,
		ChatHub:     chatHub,
		Infra:       infra,
	}
}

// Run starts the application and blocks until a termination signal is received
func (a *App) Run() {
	// Run HTTP Server in a goroutine
	go func() {
		if err := a.HttpServer.ListenAndServe(); err != nil && err != http.ErrServerClosed {
			log.Fatalf("listen: %s\n", err)
		}
	}()

	// Wait for interrupt signal to gracefully shutdown the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	log.Println("Shutting down servers...")

	// Graceful shutdown Asynq Server first
	if a.AsynqServer != nil {
		a.AsynqServer.Shutdown()
		log.Println("Asynq server stopped")
	}

	if a.AsynqClient != nil {
		if err := a.AsynqClient.Close(); err != nil {
			log.Printf("Failed to close Asynq client: %v", err)
		}
	}

	// Close face matching engines (only loaded ones hold resources)
	if a.Infra.FaceVerify != nil {
		if err := a.Infra.FaceVerify.Close(); err != nil {
			log.Printf("Failed to close face verification engines: %v", err)
		}
	}

	// Context with timeout to give HTTP server time to finish active requests
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.HttpServer.Shutdown(ctx); err != nil {
		log.Fatal("Server forced to shutdown: ", err)
	}

	log.Println("Server exiting")
}

// purgeEndedChats periodically deletes, for good, chats that ended (by an
// unmatch, a deleted account or a disbanded group) and hidden messages (of a
// deleted account in a group chat) more than EndedChatRetention ago. Every
// instance runs it; the delete is idempotent. Attachments of the deleted
// messages are then removed by purgeAbandonedMedia.
func purgeEndedChats(chats repository.ChatRepository) {
	const (
		interval = time.Hour
		batch    = 500
	)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		cutoff := time.Now().Add(-entities.EndedChatRetention)
		for _, p := range []struct {
			what  string
			purge func(context.Context, time.Time, int) (int64, error)
		}{
			{"ended chat(s)", chats.PurgeEndedConversations},
			{"hidden message(s)", chats.PurgeDeletedMessages},
		} {
			total := int64(0)
			for {
				n, err := p.purge(context.Background(), cutoff, batch)
				if err != nil {
					log.Printf("[Chat] purge of %s failed: %v", p.what, err)
					break
				}
				total += n
				if n < batch {
					break
				}
			}
			if total > 0 {
				log.Printf("[Chat] purged %d %s", total, p.what)
			}
		}
	}
}

// expirePendingOrders periodically settles payment orders left pending past
// their deadline: each is checked with its gateway, then expired if still
// unpaid. Every instance runs it; settling an order twice changes nothing.
func expirePendingOrders(p *payments.Service) {
	ticker := time.NewTicker(5 * time.Minute)
	defer ticker.Stop()
	for range ticker.C {
		n, err := p.ExpireOrders(context.Background())
		if err != nil {
			log.Printf("[Payments] expiring pending orders failed: %v", err)
			continue
		}
		if n > 0 {
			log.Printf("[Payments] settled %d pending order(s) past their deadline", n)
		}
	}
}

// remindEndingSubscriptions periodically tells users their subscription
// that does not renew ends in a few days. Every instance runs it; each end is
// reminded once.
func remindEndingSubscriptions(r *services.SubscriptionReminders) {
	ticker := time.NewTicker(time.Hour)
	defer ticker.Stop()
	for range ticker.C {
		n, err := r.Send(context.Background(), time.Now())
		if err != nil {
			log.Printf("[Subscription] reminders failed: %v", err)
			continue
		}
		if n > 0 {
			log.Printf("[Subscription] reminded %d user(s) their subscription ends soon", n)
		}
	}
}

// purgeAbandonedMedia periodically removes media nothing refers to: uploads
// never attached to anything, and attachments of deleted messages.
func purgeAbandonedMedia(mediaSvc *services.MediaService) {
	const (
		interval = time.Hour
		maxAge   = 24 * time.Hour
	)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for range ticker.C {
		removed, err := mediaSvc.PurgeUnused(context.Background(), maxAge)
		if err != nil {
			log.Printf("[Media] purge of abandoned uploads failed: %v", err)
			continue
		}
		if removed > 0 {
			log.Printf("[Media] purged %d unused file(s)", removed)
		}
	}
}

const (
	exampleBasicAuthUser = "swipee-app"
	exampleBasicAuthPass = "swipee-secret-2026"
)

// basicAuthCredentials returns the credentials protecting the pre-login
// endpoints. Development falls back to the documented example values;
// production must set them explicitly.
func basicAuthCredentials(appEnv string) (user, pass string) {
	user, pass = os.Getenv("BASIC_AUTH_USER"), os.Getenv("BASIC_AUTH_PASS")
	if appEnv == "production" {
		if user == "" || pass == "" {
			log.Fatalf("Refusing to start: BASIC_AUTH_USER and BASIC_AUTH_PASS must be set in production")
		}
		if pass == exampleBasicAuthPass {
			log.Printf("Warning: BASIC_AUTH_PASS is the example value from .env.example, which is public")
		}
		return user, pass
	}
	if user == "" {
		user = exampleBasicAuthUser
	}
	if pass == "" {
		pass = exampleBasicAuthPass
	}
	return user, pass
}

// configureTrustedProxies decides whose X-Forwarded-For header is believed
// when working out a client's address, which rate limits are keyed on.
//
// By default only private and loopback peers are trusted: that covers a reverse
// proxy on the same host or network, while a client connecting directly from
// the internet cannot pick its own address by sending the header.
// TRUSTED_PROXIES (comma-separated IPs or CIDRs) overrides the list; "none"
// trusts nobody.
func configureTrustedProxies(r *gin.Engine) {
	proxies := []string{"127.0.0.0/8", "::1/128", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "fc00::/7"}

	if raw := strings.TrimSpace(os.Getenv("TRUSTED_PROXIES")); raw != "" {
		proxies = nil
		if !strings.EqualFold(raw, "none") {
			for _, p := range strings.Split(raw, ",") {
				if p = strings.TrimSpace(p); p != "" {
					proxies = append(proxies, p)
				}
			}
		}
	}

	if err := r.SetTrustedProxies(proxies); err != nil {
		log.Fatalf("Refusing to start: invalid TRUSTED_PROXIES: %v", err)
	}
}

// accessLog is gin's request log line without the query string: the web
// app's socket carries its access token there (?token=), and invite links
// their tokens.
func accessLog(p gin.LogFormatterParams) string {
	path, _, _ := strings.Cut(p.Path, "?")
	return fmt.Sprintf("[GIN] %v | %3d | %13v | %15s | %-7s %s\n%s",
		p.TimeStamp.Format("2006/01/02 - 15:04:05"), p.StatusCode, p.Latency, p.ClientIP, p.Method, path, p.ErrorMessage)
}
