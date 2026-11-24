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
	mw := f.limiter.PerIP("login", 3, time.Minute)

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
	mw := f.limiter.PerIP("login", 1, time.Minute)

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
	login := f.limiter.PerIP("login", 1, time.Minute)
	register := f.limiter.PerIP("register", 1, time.Minute)

	request(login, "203.0.113.7", nil)
	if rec := request(register, "203.0.113.7", nil); rec.Code != http.StatusOK {
		t.Fatalf("using up the login limit blocked registration: status %d", rec.Code)
	}
}

func TestPerUserLimit(t *testing.T) {
	f := newLimiterFixture()
	mw := f.limiter.PerUser("swipe", 2, time.Minute)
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
		mw := f.limiter.PerIP("login", 1, time.Minute)
		for i := 0; i < 3; i++ {
			if rec := request(mw, "203.0.113.7", nil); rec.Code != http.StatusOK {
				t.Fatalf("status %d, want requests let through while the counter is down", rec.Code)
			}
		}
	})

	t.Run("no limiter configured", func(t *testing.T) {
		var limiter *RateLimiter // what NewRateLimiter returns without Redis
		mw := limiter.PerIP("login", 1, time.Minute)
		for i := 0; i < 3; i++ {
			if rec := request(mw, "203.0.113.7", nil); rec.Code != http.StatusOK {
				t.Fatalf("status %d, want pass-through", rec.Code)
			}
		}
	})
}
