package v1

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/services"
	"github.com/pipigendut/dating-backend/internal/testdb"
	"github.com/pipigendut/dating-backend/pkg/auth"
)

// The web app's refresh token travels only as an httpOnly cookie; the
// phones keep getting theirs in the body.
func TestWebRefreshTokenIsAnHttpOnlyCookie(t *testing.T) {
	gin.SetMode(gin.TestMode)
	t.Setenv("JWT_SECRET", "test-secret-that-is-long-enough-for-hs256")
	db := testdb.Open(t)

	email := "cookie-" + uuid.NewString()[:8] + "@example.test"
	hash, err := auth.HashPassword("correct horse")
	if err != nil {
		t.Fatal(err)
	}
	u := &entities.User{Email: &email, PasswordHash: &hash, FullName: "Cookie", Status: entities.UserStatusActive,
		DateOfBirth: time.Date(1995, 1, 1, 0, 0, 0, 0, time.UTC)}
	u.ID = uuid.New()
	if err := impl.NewUserRepo(db).CreateWithRelations(u); err != nil {
		t.Fatal(err)
	}

	svc := services.NewAuthService(impl.NewUserRepo(db), impl.NewSessionRepo(db), impl.NewDeviceRepository(db),
		impl.NewEntityRepository(db), nil, nil, identity.Verifiers{})
	h := NewAuthHandler(svc, nil)
	r := gin.New()
	r.POST("/api/v1/auth/login", h.Login)
	r.POST("/api/v1/auth/refresh", h.Refresh)
	r.POST("/api/v1/auth/logout", func(c *gin.Context) { c.Set("userID", u.ID) }, h.Logout)

	type envelope struct {
		Data map[string]any `json:"data"`
	}
	call := func(path, platform string, body any, cookie *http.Cookie) (*httptest.ResponseRecorder, envelope) {
		raw, _ := json.Marshal(body)
		req := httptest.NewRequest(http.MethodPost, "https://api.example.com"+path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-Forwarded-Proto", "https")
		if platform != "" {
			req.Header.Set("X-Client-Platform", platform)
		}
		if cookie != nil {
			req.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		r.ServeHTTP(w, req)
		var env envelope
		_ = json.Unmarshal(w.Body.Bytes(), &env)
		return w, env
	}
	refreshCookieOf := func(w *httptest.ResponseRecorder) *http.Cookie {
		for _, c := range w.Result().Cookies() {
			if c.Name == refreshCookie {
				return c
			}
		}
		return nil
	}
	login := map[string]any{"email": email, "password": "correct horse", "device": map[string]any{"device_id": "browser-1"}}

	// The web: the cookie, and no refresh token in the body.
	w, env := call("/api/v1/auth/login", "web", login, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("web login: %d %s", w.Code, w.Body)
	}
	cookie := refreshCookieOf(w)
	if cookie == nil || cookie.Value == "" || !cookie.HttpOnly || !cookie.Secure ||
		cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/api/v1/auth" || cookie.MaxAge <= 0 {
		t.Fatalf("web login cookie: %+v", cookie)
	}
	if _, ok := env.Data["refresh_token"]; ok || env.Data["token"] == "" {
		t.Fatalf("web login body: %v", env.Data)
	}

	// Refreshing with the cookie rotates it.
	w, env = call("/api/v1/auth/refresh", "web", map[string]any{"device_id": "browser-1"}, cookie)
	next := refreshCookieOf(w)
	if w.Code != http.StatusOK || next == nil || next.Value == cookie.Value || env.Data["token"] == "" {
		t.Fatalf("web refresh: %d %s, cookie %+v", w.Code, w.Body, next)
	}
	if _, ok := env.Data["refresh_token"]; ok {
		t.Fatal("the web refresh put the refresh token in the body")
	}
	// The rotated-out token no longer works.
	if w, _ = call("/api/v1/auth/refresh", "web", map[string]any{"device_id": "browser-1"}, cookie); w.Code != http.StatusUnauthorized {
		t.Fatalf("an old cookie refreshed: %d", w.Code)
	}
	// Without the web's header the cookie is not read (another site cannot
	// make a request with that header without a preflight).
	if w, _ = call("/api/v1/auth/refresh", "", map[string]any{"device_id": "browser-1"}, next); w.Code != http.StatusBadRequest {
		t.Fatalf("a refresh without the platform header: %d", w.Code)
	}

	// Logout clears it.
	w, _ = call("/api/v1/auth/logout", "web", map[string]any{"device_id": "browser-1"}, next)
	if cleared := refreshCookieOf(w); w.Code != http.StatusOK || cleared == nil || cleared.MaxAge >= 0 || cleared.Value != "" {
		t.Fatalf("logout: %d, cookie %+v", w.Code, cleared)
	}

	// The phones: the token in the body, no cookie.
	w, env = call("/api/v1/auth/login", "ios", login, nil)
	refresh, _ := env.Data["refresh_token"].(string)
	if w.Code != http.StatusOK || refresh == "" || refreshCookieOf(w) != nil {
		t.Fatalf("phone login: %d, body %v, cookies %v", w.Code, env.Data, w.Header().Values("Set-Cookie"))
	}
	w, env = call("/api/v1/auth/refresh", "ios", map[string]any{"refresh_token": refresh, "device_id": "browser-1"}, nil)
	if w.Code != http.StatusOK || env.Data["refresh_token"] == "" || refreshCookieOf(w) != nil {
		t.Fatalf("phone refresh: %d %s", w.Code, w.Body)
	}
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		t.Fatal("not JSON")
	}
}
