package bootstrap

import (
	"context"
	"fmt"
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
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/payments"
	"github.com/pipigendut/dating-backend/internal/providers/turnstile"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
	"github.com/pipigendut/dating-backend/internal/weblinks"
	wshub "github.com/pipigendut/dating-backend/internal/websocket/hub"
	"github.com/pipigendut/dating-backend/pkg/auth"
	"github.com/pipigendut/dating-backend/router"
	adminrouter "github.com/pipigendut/dating-backend/router/admin"
	v1 "github.com/pipigendut/dating-backend/router/mobile/v1"
)

var (
	logger     = logging.Component("bootstrap")
	jobsLogger = logging.Component("jobs")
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
		logging.Fatal("refusing to start", "error", err)
	}
	if err := auth.ValidateAdminConfig(infra.AppEnv); err != nil {
		logging.Fatal("refusing to start", "error", err)
	}
	if err := weblinks.Validate(); err != nil {
		logging.Fatal("refusing to start", "error", err)
	}
	adminHandler, adminAuth := initAdmin(infra, repos, svcs, chatHub)

	if !infra.Development {
		gin.SetMode(gin.ReleaseMode)
	}
	// Gin's own startup lines (one per route, debug mode warnings) are
	// written at debug, not printed to the console.
	gin.DebugPrintRouteFunc = func(method, path, handler string, handlers int) {
		logger.Debug("route", "method", method, "path", path, "handler", handler)
	}
	gin.DebugPrintFunc = func(format string, values ...any) {
		logger.Debug(strings.TrimSpace(fmt.Sprintf(format, values...)))
	}
	r := gin.New()
	// One line per request, with its id; panics are written with their stack.
	r.Use(middleware.RequestLog())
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
			Turnstile:           middleware.RequireTurnstile(turnstileVerifier(infra.AppEnv)),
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
			logging.Fatal("http server failed", "error", err)
		}
	}()

	// Wait for interrupt signal to gracefully shutdown the server
	quit := make(chan os.Signal, 1)
	signal.Notify(quit, syscall.SIGINT, syscall.SIGTERM)
	<-quit

	logger.Info("shutting down servers")

	// Graceful shutdown Asynq Server first
	if a.AsynqServer != nil {
		a.AsynqServer.Shutdown()
		logger.Info("asynq server stopped")
	}

	if a.AsynqClient != nil {
		if err := a.AsynqClient.Close(); err != nil {
			logger.Error("asynq client not closed", "error", err)
		}
	}

	// Close face matching engines (only loaded ones hold resources)
	if a.Infra.FaceVerify != nil {
		if err := a.Infra.FaceVerify.Close(); err != nil {
			logger.Error("face verification engines not closed", "error", err)
		}
	}

	// Context with timeout to give HTTP server time to finish active requests
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := a.HttpServer.Shutdown(ctx); err != nil {
		logging.Fatal("server forced to shutdown", "error", err)
	}

	logger.Info("server exiting")
	if a.Infra.CloseLogs != nil {
		_ = a.Infra.CloseLogs()
	}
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
		ctx := logging.Start(context.Background()) // each run is its own piece of work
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
				n, err := p.purge(ctx, cutoff, batch)
				if err != nil {
					jobsLogger.ErrorContext(ctx, "chat purge failed", "what", p.what, "error", err)
					break
				}
				total += n
				if n < batch {
					break
				}
			}
			if total > 0 {
				jobsLogger.InfoContext(ctx, "chat purged", "what", p.what, "count", total)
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
		ctx := logging.Start(context.Background())
		n, err := p.ExpireOrders(ctx)
		if err != nil {
			jobsLogger.ErrorContext(ctx, "pending order expiry failed", "error", err)
			continue
		}
		if n > 0 {
			jobsLogger.InfoContext(ctx, "pending orders past their deadline settled", "count", n)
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
		ctx := logging.Start(context.Background())
		n, err := r.Send(ctx, time.Now())
		if err != nil {
			jobsLogger.ErrorContext(ctx, "subscription reminders failed", "error", err)
			continue
		}
		if n > 0 {
			jobsLogger.InfoContext(ctx, "subscription ending reminders sent", "users", n)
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
		ctx := logging.Start(context.Background())
		removed, err := mediaSvc.PurgeUnused(ctx, maxAge)
		if err != nil {
			jobsLogger.ErrorContext(ctx, "abandoned upload purge failed", "error", err)
			continue
		}
		if removed > 0 {
			jobsLogger.InfoContext(ctx, "unused media purged", "count", removed)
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
			logging.Fatal("refusing to start: BASIC_AUTH_USER and BASIC_AUTH_PASS must be set in production")
		}
		if pass == exampleBasicAuthPass {
			logger.Warn("BASIC_AUTH_PASS is the public example value from .env.example")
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

// turnstileVerifier checks the Cloudflare Turnstile tokens that looking up an
// email, signing in with a password and emailing a code need. Production refuses to start
// without TURNSTILE_SECRET_KEY, or with one of Cloudflare's test keys (they
// pass or fail every token); elsewhere an empty one turns the check off.
func turnstileVerifier(appEnv string) *turnstile.Verifier {
	secret := strings.TrimSpace(os.Getenv("TURNSTILE_SECRET_KEY"))
	if appEnv == "production" && turnstile.IsTestSecret(secret) {
		logging.Fatal("refusing to start: TURNSTILE_SECRET_KEY is a Cloudflare test key; use the widget's real secret key")
	}
	if secret == "" {
		if appEnv == "production" {
			logging.Fatal("refusing to start: TURNSTILE_SECRET_KEY must be set in production")
		}
		logger.Warn("TURNSTILE_SECRET_KEY is not set: email sign-in and emailed codes are not checked for bots")
		return nil
	}
	return turnstile.New(secret)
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
		logging.Fatal("refusing to start: invalid TRUSTED_PROXIES", "error", err)
	}
}
