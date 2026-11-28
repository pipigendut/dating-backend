// Package routetest checks the route tables as a whole.
package routetest

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	adminhandler "github.com/pipigendut/dating-backend/internal/delivery/http/handler/admin"
	"github.com/pipigendut/dating-backend/internal/delivery/http/middleware"
	adminrouter "github.com/pipigendut/dating-backend/router/admin"
	v1 "github.com/pipigendut/dating-backend/router/mobile/v1"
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
	v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: pass, BasicAuthMiddleware: pass, MinAppVersion: pass, RateLimiter: limiter})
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
	v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: pass, BasicAuthMiddleware: pass, MinAppVersion: pass, RateLimiter: limiter})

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
	v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: pass, BasicAuthMiddleware: pass, MinAppVersion: refuse, RateLimiter: limiter})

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
