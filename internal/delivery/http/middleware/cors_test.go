package middleware

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/origins"
)

func corsEngine() *gin.Engine {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(CORS())
	r.POST("/api/v1/auth/login", func(c *gin.Context) { c.Status(http.StatusOK) })
	return r
}

func send(r *gin.Engine, method, origin string, preflightOf string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, "https://api.example.com/api/v1/auth/login", nil)
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	if preflightOf != "" {
		req.Header.Set("Access-Control-Request-Method", preflightOf)
		req.Header.Set("Access-Control-Request-Headers", "authorization, content-type, x-device-id")
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestCORS(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv(origins.Env, "https://app.example.com")
	r := corsEngine()

	// A preflight from the web app: allowed, with what it may send.
	w := send(r, http.MethodOptions, "https://app.example.com", http.MethodPost)
	if w.Code != http.StatusNoContent {
		t.Fatalf("preflight: %d, want 204", w.Code)
	}
	if got := w.Header().Get("Access-Control-Allow-Origin"); got != "https://app.example.com" {
		t.Fatalf("allow-origin %q", got)
	}
	for _, h := range []string{"Authorization", "Content-Type", "X-Device-ID", "X-Client-Platform", "X-App-Version", "X-Turnstile-Token", RequestIDHeader} {
		if !strings.Contains(w.Header().Get("Access-Control-Allow-Headers"), h) {
			t.Errorf("preflight does not allow %s", h)
		}
	}
	for _, h := range []string{"Retry-After", RequestIDHeader} {
		if !strings.Contains(w.Header().Get("Access-Control-Expose-Headers"), h) {
			t.Errorf("response does not expose %s", h)
		}
	}
	// The web app's refresh token is a cookie.
	if w.Header().Get("Access-Control-Allow-Credentials") != "true" {
		t.Error("credentials are not allowed for the web app")
	}

	// The request itself goes through, with the origin allowed.
	w = send(r, http.MethodPost, "https://app.example.com", "")
	if w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "https://app.example.com" {
		t.Fatalf("request: %d, allow-origin %q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
	}

	// Another site: the preflight is refused, a request gets no CORS headers.
	if w = send(r, http.MethodOptions, "https://evil.example", http.MethodPost); w.Code != http.StatusForbidden {
		t.Fatalf("foreign preflight: %d, want 403", w.Code)
	}
	if w = send(r, http.MethodPost, "https://evil.example", ""); w.Header().Get("Access-Control-Allow-Origin") != "" ||
		w.Header().Get("Access-Control-Allow-Credentials") != "" {
		t.Fatal("a foreign origin got CORS headers")
	}

	// Native apps send no Origin: nothing changes for them.
	if w = send(r, http.MethodPost, "", ""); w.Code != http.StatusOK || w.Header().Get("Access-Control-Allow-Origin") != "" {
		t.Fatalf("native request: %d, allow-origin %q", w.Code, w.Header().Get("Access-Control-Allow-Origin"))
	}
}
