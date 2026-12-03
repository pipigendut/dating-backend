// Package routetest checks the route tables as a whole.
package routetest

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	adminhandler "github.com/pipigendut/dating-backend/internal/delivery/http/handler/admin"
	"github.com/pipigendut/dating-backend/internal/delivery/http/middleware"
	"github.com/pipigendut/dating-backend/internal/ratelimit"
	adminrouter "github.com/pipigendut/dating-backend/router/admin"
	v1 "github.com/pipigendut/dating-backend/router/mobile/v1"
	"github.com/redis/go-redis/v9"
)

// TestEveryRouteLimitHasADefault registers every route the way the server
// does. RateLimiter.For panics on a scope missing from
// internal/ratelimit/defaults.go, so a typo fails here, not at deploy.
func TestEveryRouteLimitHasADefault(t *testing.T) {
	gin.SetMode(gin.TestMode)
	defer func() {
		if r := recover(); r != nil {
			t.Fatalf("registering the routes: %v", r)
		}
	}()
	limiter := middleware.NewRateLimiter(nil)
	pass := func(c *gin.Context) {}

	r := gin.New()
	v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: pass, BasicAuthMiddleware: pass, MinAppVersion: pass, RateLimiter: limiter, Turnstile: pass})
	adminrouter.Register(r, adminrouter.Config{Handler: &adminhandler.Handler{}, RateLimiter: limiter})

	if len(r.Routes()) < 100 {
		t.Fatalf("only %d routes registered; the test no longer covers the route tables", len(r.Routes()))
	}
}

// Plans and packs are given only by a verified payment or from the
// dashboard. The app API once had endpoints that granted them to any
// signed-in user for free; nothing like them may come back.
func TestTheAppCannotGrantItselfPurchases(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := middleware.NewRateLimiter(nil)
	pass := func(c *gin.Context) {}
	r := gin.New()
	v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: pass, BasicAuthMiddleware: pass, MinAppVersion: pass, RateLimiter: limiter, Turnstile: pass})

	for _, route := range r.Routes() {
		if route.Method == "GET" {
			continue
		}
		if strings.Contains(route.Path, "purchase") || strings.Contains(route.Path, "/subscribe") {
			t.Errorf("%s %s lets the app grant itself a plan or pack", route.Method, route.Path)
		}
	}
}

// Every route of the app API turns away builds that must update, the
// WebSocket too; only what others call (payment webhooks, the web build's
// pages) does not.
func TestEveryAppRouteChecksTheAppVersion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	limiter := middleware.NewRateLimiter(nil)
	pass := func(c *gin.Context) {}
	refuse := func(c *gin.Context) { c.AbortWithStatus(http.StatusUpgradeRequired) }
	r := gin.New()
	// The handlers are empty: a request that gets past the check panics.
	r.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusTeapot) }))
	v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: pass, BasicAuthMiddleware: pass, MinAppVersion: refuse, RateLimiter: limiter, Turnstile: pass})

	unchecked := map[string]bool{
		"POST /api/v1/payments/webhooks/:provider": true,
		"GET /api/v1/pages/:key":                   true,
	}
	sawWs := false
	for _, route := range r.Routes() {
		name := route.Method + " " + route.Path
		sawWs = sawWs || name == "GET /api/v1/ws"
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(route.Method, strings.ReplaceAll(route.Path, ":", "x"), nil))
		checked := w.Code == http.StatusUpgradeRequired
		if checked == unchecked[name] {
			t.Errorf("%s: checks the app version = %v", name, checked)
		}
	}
	if !sawWs {
		t.Error("the WebSocket route is not registered")
	}
}

// Looking up an email, signing in with a password and emailing a code
// (sign-up, password reset) need a Turnstile token; nothing else on the auth
// routes does.
func TestEmailSignInRoutesNeedTurnstile(t *testing.T) {
	gin.SetMode(gin.TestMode)
	pass := func(c *gin.Context) {}
	refuse := func(c *gin.Context) { c.AbortWithStatus(http.StatusForbidden) }
	r := gin.New()
	// The handlers are empty: a request that gets past the middleware panics.
	r.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusTeapot) }))
	v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: pass, BasicAuthMiddleware: pass, MinAppVersion: pass, RateLimiter: middleware.NewRateLimiter(nil), Turnstile: refuse})

	guarded := map[string]bool{
		"POST /api/v1/auth/check-email": true,
		"POST /api/v1/auth/login":       true,
		"POST /api/v1/auth/email-codes": true,
	}
	for _, route := range r.Routes() {
		name := route.Method + " " + route.Path
		if !strings.HasPrefix(route.Path, "/api/v1/auth/") {
			continue
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(route.Method, strings.ReplaceAll(route.Path, ":", "x"), nil))
		if checked := w.Code == http.StatusForbidden; checked != guarded[name] {
			t.Errorf("%s: needs a Turnstile token = %v", name, checked)
		}
		delete(guarded, name)
	}
	for name := range guarded {
		t.Errorf("%s is not registered", name)
	}
}

// The app asks for an Apple nonce before every Apple sign-in, without a
// login: the route is open and limited per address under its own scope.
// Against a real Redis (skipped unless TEST_REDIS_ADDR is set), which the
// limiter needs to count.
func TestAppleNonceRouteIsOpenAndLimited(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR is not set")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr, DB: 15})
	defer func() { _ = rdb.Close() }()

	gin.SetMode(gin.TestMode)
	refuse := func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }
	r := gin.New()
	// The handlers are empty: a request that gets past the middleware panics.
	r.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusTeapot) }))
	v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: refuse, BasicAuthMiddleware: refuse, MinAppVersion: func(*gin.Context) {}, RateLimiter: middleware.NewRateLimiter(rdb), Turnstile: func(*gin.Context) {}})

	ip := fmt.Sprintf("198.51.100.%d", time.Now().UnixNano()%250+1)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/auth/apple/nonce", nil)
	req.RemoteAddr = ip + ":40000"
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)

	if w.Code != http.StatusTeapot {
		t.Fatalf("status %d: the request did not reach the handler without a login", w.Code)
	}
	if got, want := w.Header().Get("X-RateLimit-Limit"), strconv.Itoa(ratelimit.Defaults["auth-apple-nonce"].Limit.Max); got != want {
		t.Fatalf("X-RateLimit-Limit = %q, want %s", got, want)
	}
	keys, err := rdb.Keys(context.Background(), "ratelimit:auth-apple-nonce:ip:"+ip+":*").Result()
	if err != nil || len(keys) != 1 {
		t.Fatalf("auth-apple-nonce counted the address in %v (err %v), want one key", keys, err)
	}
	rdb.Del(context.Background(), keys...)
}

// Download my data needs a login and is limited per user under its own
// scope, a few a day. Against a real Redis (skipped unless TEST_REDIS_ADDR is
// set), which the limiter needs to count.
func TestDataExportRouteIsSignedInAndLimited(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR is not set")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr, DB: 15})
	defer func() { _ = rdb.Close() }()
	gin.SetMode(gin.TestMode)

	serve := func(auth gin.HandlerFunc) *httptest.ResponseRecorder {
		r := gin.New()
		// The handlers are empty: a request that gets past the middleware panics.
		r.Use(gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, _ any) { c.AbortWithStatus(http.StatusTeapot) }))
		v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: auth, BasicAuthMiddleware: auth, MinAppVersion: func(*gin.Context) {}, RateLimiter: middleware.NewRateLimiter(rdb), Turnstile: func(*gin.Context) {}})
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/api/v1/users/me/export", nil))
		return w
	}

	if w := serve(func(c *gin.Context) { c.AbortWithStatus(http.StatusUnauthorized) }); w.Code != http.StatusUnauthorized {
		t.Fatalf("status %d without a login, want 401", w.Code)
	}

	userID := uuid.New()
	w := serve(func(c *gin.Context) { c.Set("userID", userID) })
	if w.Code != http.StatusTeapot {
		t.Fatalf("status %d: a signed-in request did not reach the handler", w.Code)
	}
	if got, want := w.Header().Get("X-RateLimit-Limit"), strconv.Itoa(ratelimit.Defaults["data-export"].Limit.Max); got != want {
		t.Fatalf("X-RateLimit-Limit = %q, want %s", got, want)
	}
	if d := ratelimit.Defaults["data-export"]; d.Per != ratelimit.PerUser || d.Limit.Max > 5 || d.Limit.Window < 24*time.Hour {
		t.Fatalf("data-export limit = %+v, want a few per day per user", d)
	}
	keys, err := rdb.Keys(context.Background(), "ratelimit:data-export:user:"+userID.String()+":*").Result()
	if err != nil || len(keys) != 1 {
		t.Fatalf("data-export counted the user in %v (err %v), want one key", keys, err)
	}
	baseline, _ := rdb.Keys(context.Background(), "ratelimit:api:user:"+userID.String()+":*").Result()
	rdb.Del(context.Background(), append(keys, baseline...)...)
}
