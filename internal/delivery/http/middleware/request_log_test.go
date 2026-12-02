package middleware

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/logging"
)

// Every request gets a UUID, sent back in X-Request-ID and carried by the
// lines written while handling it; a client's own UUID is kept.
func TestRequestLogPairsRequestAndResponse(t *testing.T) {
	gin.SetMode(gin.TestMode)
	var seen string
	r := gin.New()
	r.Use(RequestLog())
	r.GET("/x", func(c *gin.Context) {
		seen = logging.UUID(c.Request.Context())
		c.Status(http.StatusNoContent)
	})
	r.GET("/boom", func(*gin.Context) { panic("boom") })

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/x", nil))
	id := w.Header().Get(RequestIDHeader)
	if _, err := uuid.Parse(id); err != nil || id != seen {
		t.Fatalf("response id %q, handler saw %q", id, seen)
	}

	mine := uuid.NewString()
	req := httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(RequestIDHeader, mine)
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Header().Get(RequestIDHeader) != mine || seen != mine {
		t.Fatalf("the client's id was not kept: %q / %q", w.Header().Get(RequestIDHeader), seen)
	}

	req = httptest.NewRequest(http.MethodGet, "/x", nil)
	req.Header.Set(RequestIDHeader, "not-a-uuid")
	w = httptest.NewRecorder()
	r.ServeHTTP(w, req)
	if w.Header().Get(RequestIDHeader) == "not-a-uuid" {
		t.Fatal("a non-UUID id was taken")
	}

	w = httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/boom", nil))
	if w.Code != http.StatusInternalServerError || w.Header().Get(RequestIDHeader) == "" {
		t.Fatalf("panic answered %d, id %q", w.Code, w.Header().Get(RequestIDHeader))
	}
}

func TestAccessLineOfAFailedRequest(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(prev)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestLog())
	r.GET("/fail", func(c *gin.Context) { c.Status(http.StatusBadGateway) })
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/fail", nil).WithContext(context.Background()))
	line := buf.String()
	if !strings.Contains(line, "level=ERROR") || !strings.Contains(line, "status=502") || !strings.Contains(line, "path=/fail") {
		t.Fatalf("access line = %q", line)
	}
}

// The access line never holds a query string: the web socket's access token
// and invite tokens travel there.
func TestAccessLineLeavesOutTheQuery(t *testing.T) {
	var buf bytes.Buffer
	prev := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	defer slog.SetDefault(prev)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(RequestLog())
	r.GET("/api/v1/ws", func(c *gin.Context) { c.Status(http.StatusSwitchingProtocols) })
	r.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/api/v1/ws?token=eyJhbGciOi.secret", nil))
	line := buf.String()
	if strings.Contains(line, "token") || strings.Contains(line, "secret") || !strings.Contains(line, "/api/v1/ws") {
		t.Fatalf("access line %q", line)
	}
}
