// Package routetest checks the route tables as a whole.
package routetest

import (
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
	v1.RegisterRoutes(r, &v1.Handlers{}, v1.RouterConfig{AuthMiddleware: pass, BasicAuthMiddleware: pass, RateLimiter: limiter})
	adminrouter.Register(r, adminrouter.Config{Handler: &adminhandler.Handler{}, RateLimiter: limiter})

	if len(r.Routes()) < 100 {
		t.Fatalf("only %d routes registered; the test no longer covers the route tables", len(r.Routes()))
	}
}
