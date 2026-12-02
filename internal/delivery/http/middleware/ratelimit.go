package middleware

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/ratelimit"
	"github.com/redis/go-redis/v9"
)

var limitLogger = logging.Component("ratelimit")

// windowCounter counts hits per key within a fixed time window.
type windowCounter interface {
	// Hit records one hit and returns how many the key has in the current window.
	Hit(ctx context.Context, key string, window time.Duration) (int64, error)
}

// redisCounter shares the counts between all instances of the app.
type redisCounter struct {
	redis *redis.Client
}

func (c redisCounter) Hit(ctx context.Context, key string, window time.Duration) (int64, error) {
	count, err := c.redis.Incr(ctx, key).Result()
	if err != nil {
		return 0, err
	}
	if count == 1 {
		// First hit of the window: let the key expire with it.
		if err := c.redis.Expire(ctx, key, window).Err(); err != nil {
			return count, err
		}
	}
	return count, nil
}

// RateLimiter builds per-route rate limits. Without Redis it counts nothing and
// lets every request through, so routes can be wired unconditionally; a nil
// *RateLimiter behaves the same.
//
// Every limit is declared in its catalog with its default, and resolved on
// each request against the overrides in the rate_limits app config, so an
// admin can change a limit without a deploy.
type RateLimiter struct {
	counter windowCounter // nil without Redis
	now     func() time.Time
	catalog *ratelimit.Catalog
}

func NewRateLimiter(rdb *redis.Client) *RateLimiter {
	l := &RateLimiter{now: time.Now, catalog: ratelimit.NewDefaultCatalog()}
	if rdb != nil {
		l.counter = redisCounter{redis: rdb}
	}
	return l
}

// Catalog returns the declared limits and their overrides (nil for a nil limiter).
func (l *RateLimiter) Catalog() *ratelimit.Catalog {
	if l == nil {
		return nil
	}
	return l.catalog
}

// declare records a limit in the catalog (a no-op when it is already there).
func (l *RateLimiter) declare(scope, per string, max int, window time.Duration) {
	if l != nil && l.catalog != nil {
		l.catalog.Declare(scope, per, ratelimit.Limit{Max: max, Window: window})
	}
}

// resolve is the limit that applies now: the override of scope, or the default.
func (l *RateLimiter) resolve(scope string, max int, window time.Duration) (int, time.Duration) {
	if l.catalog == nil {
		return max, window
	}
	r := l.catalog.Resolve(scope, ratelimit.Limit{Max: max, Window: window})
	return r.Max, r.Window
}

// For limits a route by its scope, with the default written in
// ratelimit.Defaults (per user or per address, as listed there) unless an
// admin overrode it. A scope missing from Defaults is a programming error and
// panics when the routes are registered, so the server does not start.
func (l *RateLimiter) For(scope string) gin.HandlerFunc {
	d, ok := ratelimit.Defaults[scope]
	if !ok {
		panic(fmt.Sprintf("rate limit %q has no default: add it to internal/ratelimit/defaults.go", scope))
	}
	if d.Per == ratelimit.PerIP {
		return l.perIP(scope, d.Limit.Max, d.Limit.Window)
	}
	return l.perUser(scope, d.Limit.Max, d.Limit.Window)
}

// perIP limits requests by client address, for routes reachable without
// logging in (login, registration, anonymous uploads).
func (l *RateLimiter) perIP(scope string, max int, window time.Duration) gin.HandlerFunc {
	l.declare(scope, ratelimit.PerIP, max, window)
	return l.limit(scope, max, window, func(c *gin.Context) string { return "ip:" + c.ClientIP() })
}

// perUser limits requests by authenticated user and must run after the auth
// middleware. Without a user it falls back to the client address.
func (l *RateLimiter) perUser(scope string, max int, window time.Duration) gin.HandlerFunc {
	l.declare(scope, ratelimit.PerUser, max, window)
	return l.limit(scope, max, window, func(c *gin.Context) string {
		if v, ok := c.Get("userID"); ok {
			if id, ok := v.(uuid.UUID); ok {
				return "user:" + id.String()
			}
		}
		return "ip:" + c.ClientIP()
	})
}

// Allow records one hit of subject under scope and reports whether it is within
// the scope's limit (ratelimit.Defaults, or its override), and if not, how long
// until the window resets. It is for limits outside HTTP routes (chat messages
// over the WebSocket). A nil limiter allows everything; so does an unreachable
// counter (logged), so a Redis hiccup never takes the app down with it. An
// unknown scope is allowed and logged.
func (l *RateLimiter) Allow(ctx context.Context, scope, subject string) (bool, time.Duration) {
	d, ok := ratelimit.Defaults[scope]
	if !ok {
		limitLogger.WarnContext(ctx, "scope has no default in internal/ratelimit/defaults.go, not limited", "scope", scope)
		return true, 0
	}
	res := l.hit(ctx, scope, subject, d.Limit.Max, d.Limit.Window)
	return res.allowed, res.retryAfter
}

// decision is the outcome of one hit.
type decision struct {
	allowed    bool
	limit      int // the max that applied
	remaining  int
	retryAfter time.Duration
	counted    bool // false when there is no counter or it failed
}

func (l *RateLimiter) hit(ctx context.Context, scope, subject string, max int, window time.Duration) decision {
	if l == nil || l.counter == nil {
		return decision{allowed: true}
	}
	max, window = l.resolve(scope, max, window)
	// Fixed window: every key is bound to the window it was created in.
	now := l.now()
	windowStart := now.Truncate(window)
	key := fmt.Sprintf("ratelimit:%s:%s:%d", scope, subject, windowStart.Unix())

	count, err := l.counter.Hit(ctx, key, window)
	if err != nil {
		limitLogger.ErrorContext(ctx, "counter unavailable, letting the request through", "scope", scope, "error", err)
		return decision{allowed: true}
	}
	d := decision{allowed: count <= int64(max), limit: max, remaining: max - int(count), counted: true}
	if d.remaining < 0 {
		d.remaining = 0
	}
	if !d.allowed {
		d.retryAfter = windowStart.Add(window).Sub(now)
	}
	return d
}

func (l *RateLimiter) limit(scope string, max int, window time.Duration, subject func(*gin.Context) string) gin.HandlerFunc {
	if l == nil || l.counter == nil {
		return func(c *gin.Context) { c.Next() }
	}

	return func(c *gin.Context) {
		d := l.hit(c.Request.Context(), scope, subject(c), max, window)
		if d.counted {
			// The tightest limit on the route wins the headers: they run in
			// order and a later (route) limit overwrites an earlier (baseline) one.
			c.Header("X-RateLimit-Limit", strconv.Itoa(d.limit))
			c.Header("X-RateLimit-Remaining", strconv.Itoa(d.remaining))
		}
		if !d.allowed {
			c.Header("Retry-After", strconv.Itoa(int(d.retryAfter.Seconds())+1))
			base.Error(c, http.StatusTooManyRequests, "Too many requests, please slow down", nil)
			c.Abort()
			return
		}
		c.Next()
	}
}

// Then runs first and, unless it aborted the request, next. first must not
// call c.Next() itself (AuthMiddleware does not). It lets a route-wide
// middleware such as authentication carry a limit that needs its result (the
// user) without listing both on every route.
func Then(first, next gin.HandlerFunc) gin.HandlerFunc {
	return func(c *gin.Context) {
		first(c)
		if c.IsAborted() {
			return
		}
		next(c)
	}
}
