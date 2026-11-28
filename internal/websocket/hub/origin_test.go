package hub

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/pipigendut/dating-backend/internal/origins"
)

// The rules are package origins'; the WebSocket adds only that native apps
// (no Origin header) may always connect.
func TestCheckOrigin(t *testing.T) {
	t.Setenv("APP_ENV", "production")
	t.Setenv(origins.Env, "https://app.example.com")
	for origin, want := range map[string]bool{
		"":                        true,
		"https://app.example.com": true,
		"https://evil.example":    false,
	} {
		r := httptest.NewRequest(http.MethodGet, "https://api.example.com/api/v1/ws", nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if got := checkOrigin(r); got != want {
			t.Errorf("checkOrigin(%q) = %v, want %v", origin, got, want)
		}
	}
}
