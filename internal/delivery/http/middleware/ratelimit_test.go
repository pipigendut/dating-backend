package middleware

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/ratelimit"
	"github.com/pipigendut/dating-backend/pkg/auth"
)

// memoryCounter is an in-process windowCounter.
type memoryCounter struct {
	mu   sync.Mutex
	hits map[string]int64
	err  error
}

func (m *memoryCounter) Hit(_ context.Context, key string, _ time.Duration) (int64, error) {
	if m.err != nil {
		return 0, m.err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.hits[key]++
	return m.hits[key], nil
}

type limiterFixture struct {
	limiter *RateLimiter
	counter *memoryCounter
	now     time.Time
}

func newLimiterFixture() *limiterFixture {
	f := &limiterFixture{
		counter: &memoryCounter{hits: map[string]int64{}},
		now:     time.Date(2026, 1, 1, 12, 0, 10, 0, time.UTC),
	}
	f.limiter = &RateLimiter{counter: f.counter, now: func() time.Time { return f.now }}
	return f
}

// request sends one request through mw and returns the recorder.
func request(mw gin.HandlerFunc, ip string, userID *uuid.UUID) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.Use(func(c *gin.Context) {
		if userID != nil {
			c.Set("userID", *userID)
		}
	})
	r.POST("/x", mw, func(c *gin.Context) { c.Status(http.StatusOK) })

	req := httptest.NewRequest(http.MethodPost, "/x", nil)
	req.RemoteAddr = ip + ":50000"
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestPerIPLimit(t *testing.T) {
	f := newLimiterFixture()
	mw := f.limiter.perIP("login", 3, time.Minute)

	for i := 1; i <= 3; i++ {
		if rec := request(mw, "203.0.113.7", nil); rec.Code != http.StatusOK {
			t.Fatalf("request %d: status %d, want 200", i, rec.Code)
		}
	}

	rec := request(mw, "203.0.113.7", nil)
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("request over the limit: status %d, want 429", rec.Code)
	}
	// 12:00:10 in a one-minute window: 50 seconds remain.
	if got, _ := strconv.Atoi(rec.Header().Get("Retry-After")); got < 50 || got > 51 {
		t.Fatalf("Retry-After = %q, want about 50 seconds", rec.Header().Get("Retry-After"))
	}

	if rec := request(mw, "203.0.113.8", nil); rec.Code != http.StatusOK {
		t.Fatalf("a different address was limited too: status %d", rec.Code)
	}
}

func TestLimitResetsWithTheWindow(t *testing.T) {
	f := newLimiterFixture()
	mw := f.limiter.perIP("login", 1, time.Minute)

	request(mw, "203.0.113.7", nil)
	if rec := request(mw, "203.0.113.7", nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("status %d, want 429 inside the window", rec.Code)
	}

	f.now = f.now.Add(time.Minute)
	if rec := request(mw, "203.0.113.7", nil); rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200 in the next window", rec.Code)
	}
}

func TestScopesAreCountedSeparately(t *testing.T) {
	f := newLimiterFixture()
	login := f.limiter.perIP("login", 1, time.Minute)
	register := f.limiter.perIP("register", 1, time.Minute)

	request(login, "203.0.113.7", nil)
	if rec := request(register, "203.0.113.7", nil); rec.Code != http.StatusOK {
		t.Fatalf("using up the login limit blocked registration: status %d", rec.Code)
	}
}

func TestPerUserLimit(t *testing.T) {
	f := newLimiterFixture()
	mw := f.limiter.perUser("swipe", 2, time.Minute)
	alice, bob := uuid.New(), uuid.New()

	// Two users behind the same address (e.g. a mobile carrier's NAT).
	request(mw, "203.0.113.7", &alice)
	request(mw, "203.0.113.7", &alice)
	if rec := request(mw, "203.0.113.7", &alice); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("alice over her limit: status %d, want 429", rec.Code)
	}
	if rec := request(mw, "203.0.113.7", &bob); rec.Code != http.StatusOK {
		t.Fatalf("bob was limited by alice's requests: status %d", rec.Code)
	}

	// The limit follows the user, not the address.
	if rec := request(mw, "198.51.100.9", &alice); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("alice escaped her limit by changing address: status %d", rec.Code)
	}
}

func TestLimiterFailsOpen(t *testing.T) {
	t.Run("counter error", func(t *testing.T) {
		f := newLimiterFixture()
		f.counter.err = errors.New("redis down")
		mw := f.limiter.perIP("login", 1, time.Minute)
		for i := 0; i < 3; i++ {
			if rec := request(mw, "203.0.113.7", nil); rec.Code != http.StatusOK {
				t.Fatalf("status %d, want requests let through while the counter is down", rec.Code)
			}
		}
	})

	t.Run("no limiter configured", func(t *testing.T) {
		var limiter *RateLimiter // what NewRateLimiter returns without Redis
		mw := limiter.perIP("login", 1, time.Minute)
		for i := 0; i < 3; i++ {
			if rec := request(mw, "203.0.113.7", nil); rec.Code != http.StatusOK {
				t.Fatalf("status %d, want pass-through", rec.Code)
			}
		}
	})
}

func TestLimitHeaders(t *testing.T) {
	f := newLimiterFixture()
	mw := f.limiter.perIP("login", 2, time.Minute)

	rec := request(mw, "203.0.113.7", nil)
	if rec.Header().Get("X-RateLimit-Limit") != "2" || rec.Header().Get("X-RateLimit-Remaining") != "1" {
		t.Fatalf("first request headers: limit %q remaining %q, want 2 and 1",
			rec.Header().Get("X-RateLimit-Limit"), rec.Header().Get("X-RateLimit-Remaining"))
	}
	request(mw, "203.0.113.7", nil)
	rec = request(mw, "203.0.113.7", nil)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("X-RateLimit-Remaining") != "0" {
		t.Fatalf("over the limit: status %d remaining %q, want 429 and 0", rec.Code, rec.Header().Get("X-RateLimit-Remaining"))
	}

	var none *RateLimiter
	if rec := request(none.perIP("login", 2, time.Minute), "203.0.113.7", nil); rec.Header().Get("X-RateLimit-Limit") != "" {
		t.Fatal("headers were sent without a limiter")
	}
}

// TestAuthThenLimit runs the real AuthMiddleware combined with a per-user
// limit, the way every signed-in route of the app is wired.
func TestAuthThenLimit(t *testing.T) {
	f := newLimiterFixture()
	mw := Then(AuthMiddleware(), f.limiter.perUser("api", 2, time.Minute))
	gin.SetMode(gin.TestMode)
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	handled := 0
	r.GET("/x", mw, func(c *gin.Context) {
		handled++
		if _, ok := c.Get("userID"); !ok {
			t.Error("the handler ran without a user")
		}
		c.Status(http.StatusOK)
	})
	send := func(token string) int {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		req.RemoteAddr = "203.0.113.7:50000"
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		return rec.Code
	}

	// Unauthenticated requests are refused by auth and never counted.
	for i := 0; i < 5; i++ {
		if code := send("not-a-token"); code != http.StatusUnauthorized {
			t.Fatalf("bad token: status %d, want 401", code)
		}
	}
	if len(f.counter.hits) != 0 {
		t.Fatalf("refused requests were counted: %v", f.counter.hits)
	}

	alice, err := auth.GenerateToken(uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	bob, _ := auth.GenerateToken(uuid.New())
	for i := 1; i <= 2; i++ {
		if code := send(alice); code != http.StatusOK {
			t.Fatalf("alice's request %d: status %d, want 200", i, code)
		}
	}
	if code := send(alice); code != http.StatusTooManyRequests {
		t.Fatalf("alice's third request: status %d, want 429", code)
	}
	if code := send(bob); code != http.StatusOK {
		t.Fatalf("bob, at the same address, was limited by alice: status %d", code)
	}
	if handled != 3 {
		t.Fatalf("handler ran %d times, want 3 (once per allowed request)", handled)
	}
}

func TestAllow(t *testing.T) {
	ctx := context.Background()
	f := newLimiterFixture()
	max := ratelimit.Defaults["chat-message"].Limit.Max
	for i := 0; i < max; i++ {
		if ok, _ := f.limiter.Allow(ctx, "chat-message", "u1"); !ok {
			t.Fatalf("hit %d refused", i+1)
		}
	}
	ok, retry := f.limiter.Allow(ctx, "chat-message", "u1")
	if ok || retry != 50*time.Second {
		t.Fatalf("hit over the default: ok %v retry %v, want refused with 50s left", ok, retry)
	}
	if ok, _ := f.limiter.Allow(ctx, "chat-message", "u2"); !ok {
		t.Fatal("another subject was refused")
	}
	if ok, _ := f.limiter.Allow(ctx, "no-such-scope", "u1"); !ok {
		t.Fatal("an unknown scope was refused (it should be let through and logged)")
	}

	var none *RateLimiter
	if ok, _ := none.Allow(ctx, "chat-message", "u1"); !ok {
		t.Fatal("a nil limiter refused")
	}
	f.counter.err = errors.New("redis down")
	if ok, _ := f.limiter.Allow(ctx, "chat-message", "u1"); !ok {
		t.Fatal("refused while the counter is down")
	}
}

func TestOverridesApplyWithoutRestart(t *testing.T) {
	f := newLimiterFixture()
	f.limiter.catalog = ratelimit.NewCatalog()
	raw := ""
	f.limiter.catalog.UseOverrides(func() string { return raw })
	mw := f.limiter.perIP("login", 2, time.Minute)

	if !f.limiter.catalog.Known("login") {
		t.Fatal("the route's limit was not declared")
	}
	request(mw, "203.0.113.7", nil)
	request(mw, "203.0.113.7", nil)
	if rec := request(mw, "203.0.113.7", nil); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("default limit: status %d, want 429", rec.Code)
	}

	// An admin raises the limit: the same middleware lets the next request through.
	raw = `{"login": {"max": 5}}`
	rec := request(mw, "203.0.113.7", nil)
	if rec.Code != http.StatusOK || rec.Header().Get("X-RateLimit-Limit") != "5" {
		t.Fatalf("after raising: status %d limit %q, want 200 and 5", rec.Code, rec.Header().Get("X-RateLimit-Limit"))
	}

	// Allow (chat) follows overrides too.
	raw = `{"chat-message": {"max": 1}}`
	if ok, _ := f.limiter.Allow(context.Background(), "chat-message", "u1"); !ok {
		t.Fatal("first chat hit refused")
	}
	if ok, _ := f.limiter.Allow(context.Background(), "chat-message", "u1"); ok {
		t.Fatal("the override of 1 was not applied to Allow")
	}
}

func TestForUsesTheDefaultsTable(t *testing.T) {
	f := newLimiterFixture()
	f.limiter.catalog = ratelimit.NewDefaultCatalog()

	// auth-register is per address in the table: two users at one address share it.
	reg := ratelimit.Defaults["auth-register"]
	if reg.Per != ratelimit.PerIP {
		t.Fatalf("auth-register per %q, want ip", reg.Per)
	}
	mw := f.limiter.For("auth-register")
	alice, bob := uuid.New(), uuid.New()
	for i := 0; i < reg.Limit.Max; i++ {
		request(mw, "203.0.113.7", &alice)
	}
	rec := request(mw, "203.0.113.7", &bob)
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("X-RateLimit-Limit") != strconv.Itoa(reg.Limit.Max) {
		t.Fatalf("over the default of %d: status %d limit %q", reg.Limit.Max, rec.Code, rec.Header().Get("X-RateLimit-Limit"))
	}

	// swipe is per user: another user at the same address is not affected.
	swipe := f.limiter.For("swipe")
	for i := 0; i < ratelimit.Defaults["swipe"].Limit.Max; i++ {
		request(swipe, "198.51.100.1", &alice)
	}
	if rec := request(swipe, "198.51.100.1", &alice); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("alice over the swipe default: status %d", rec.Code)
	}
	if rec := request(swipe, "198.51.100.1", &bob); rec.Code != http.StatusOK {
		t.Fatalf("bob limited by alice: status %d", rec.Code)
	}
}

func TestForRefusesAScopeWithoutDefault(t *testing.T) {
	defer func() {
		if r := recover(); r == nil {
			t.Fatal("For accepted a scope missing from ratelimit.Defaults")
		}
	}()
	NewRateLimiter(nil).For("profile-updte")
}
