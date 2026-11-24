package hub

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCheckOrigin(t *testing.T) {
	cases := []struct {
		name    string
		appEnv  string
		allowed string
		origin  string
		want    bool
	}{
		{"no origin header", "production", "", "", true},
		{"same host, as native clients send", "production", "", "https://api.example.com", true},
		{"foreign origin in production", "production", "", "https://evil.example", false},
		{"listed origin in production", "production", "https://app.example.com, https://admin.example.com", "https://admin.example.com", true},
		{"unlisted origin in production", "production", "https://app.example.com", "https://evil.example", false},
		{"wildcard", "production", "*", "https://anything.example", true},
		{"foreign origin in development", "development", "", "http://localhost:8081", true},
		{"explicit list also applies in development", "development", "https://app.example.com", "http://localhost:8081", false},
		{"malformed origin", "production", "", "://bad", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("APP_ENV", tc.appEnv)
			t.Setenv("WS_ALLOWED_ORIGINS", tc.allowed)

			r := httptest.NewRequest(http.MethodGet, "https://api.example.com/api/v1/ws", nil)
			if tc.origin != "" {
				r.Header.Set("Origin", tc.origin)
			}
			if got := checkOrigin(r); got != tc.want {
				t.Fatalf("checkOrigin = %v, want %v", got, tc.want)
			}
		})
	}
}
