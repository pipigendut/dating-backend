package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/delivery/http/clientinfo"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/redis/go-redis/v9"
)

type seenDevices struct {
	repository.DeviceRepository
	writes []repository.DeviceSeen
}

func (d *seenDevices) Seen(_ context.Context, _ uuid.UUID, _ string, seen repository.DeviceSeen) error {
	d.writes = append(d.writes, seen)
	return nil
}

// memGate lets one write through per key until reset.
type memGate map[string]bool

func (g memGate) Due(_ context.Context, key string, _ time.Duration) bool {
	if g[key] {
		return false
	}
	g[key] = true
	return true
}

func TestDeviceSeen(t *testing.T) {
	gin.SetMode(gin.TestMode)
	devices := &seenDevices{}
	gate := memGate{}
	user := uuid.New()

	r := gin.New()
	r.GET("/x", func(c *gin.Context) { c.Set("userID", user) }, DeviceSeen(devices, gate), func(c *gin.Context) { c.Status(http.StatusNoContent) })
	call := func(headers map[string]string) int {
		req := httptest.NewRequest(http.MethodGet, "/x", nil)
		for k, v := range headers {
			req.Header.Set(k, v)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		return w.Code
	}
	app := map[string]string{
		clientinfo.HeaderDeviceID:   "phone-1",
		clientinfo.HeaderPlatform:   "Android",
		clientinfo.HeaderAppVersion: "1.3.0",
		"User-Agent":                "okhttp/4.12",
	}

	if code := call(map[string]string{"User-Agent": "curl"}); code != http.StatusNoContent || len(devices.writes) != 0 {
		t.Fatalf("a request without a device: code %d, writes %d", code, len(devices.writes))
	}

	call(app)
	if len(devices.writes) != 1 {
		t.Fatalf("writes = %d, want 1", len(devices.writes))
	}
	got := devices.writes[0]
	if got.Platform != entities.PlatformAndroid || got.AppVersion != "1.3.0" || got.UserAgent != "okhttp/4.12" || got.IP == "" {
		t.Fatalf("recorded %+v", got)
	}

	// Within the period nothing more is written, and the request still goes through.
	if code := call(app); code != http.StatusNoContent || len(devices.writes) != 1 {
		t.Fatalf("second request: code %d, writes %d", code, len(devices.writes))
	}

	// A platform that isn't one is not recorded as one.
	delete(gate, user.String()+":phone-1")
	odd := map[string]string{clientinfo.HeaderDeviceID: "phone-1", clientinfo.HeaderPlatform: "symbian"}
	call(odd)
	if last := devices.writes[len(devices.writes)-1]; last.Platform != "" {
		t.Fatalf("platform recorded as %q", last.Platform)
	}
}

// Against a real Redis (skipped unless TEST_REDIS_ADDR is set).
func TestRedisSeenGate(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR is not set")
	}
	rdb := redis.NewClient(&redis.Options{Addr: addr, DB: 15})
	defer func() { _ = rdb.Close() }()
	gate := RedisSeenGate{Client: rdb}
	ctx := context.Background()
	key := uuid.NewString()

	if !gate.Due(ctx, key, 300*time.Millisecond) {
		t.Fatal("first write was not due")
	}
	if gate.Due(ctx, key, 300*time.Millisecond) {
		t.Fatal("second write within the period was due")
	}
	time.Sleep(400 * time.Millisecond)
	if !gate.Due(ctx, key, 300*time.Millisecond) {
		t.Fatal("write after the period was not due")
	}
}
