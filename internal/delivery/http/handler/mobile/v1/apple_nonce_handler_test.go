package v1

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/pipigendut/dating-backend/internal/services"
)

// fixedApple issues one known nonce.
type fixedApple struct{ nonce identity.Nonce }

func (a fixedApple) IssueNonce(context.Context) (*identity.Nonce, error) { return &a.nonce, nil }
func (fixedApple) Verify(context.Context, string) (*identity.Identity, error) {
	return nil, identity.ErrInvalidToken
}

func TestAppleNonce(t *testing.T) {
	gin.SetMode(gin.TestMode)
	expires := time.Date(2026, 1, 1, 12, 10, 0, 0, time.UTC)
	call := func(ids identity.Verifiers) (*httptest.ResponseRecorder, map[string]any) {
		h := NewAuthHandler(services.NewAuthService(nil, nil, nil, nil, nil, ids), nil)
		r := gin.New()
		r.POST("/auth/apple/nonce", h.AppleNonce)
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodPost, "/auth/apple/nonce", nil))
		var body map[string]any
		_ = json.Unmarshal(w.Body.Bytes(), &body)
		return w, body
	}

	w, body := call(identity.Verifiers{identity.Apple: fixedApple{identity.Nonce{Value: "n-1", ExpiresAt: expires}}})
	data, _ := body["data"].(map[string]any)
	if w.Code != http.StatusOK || data["nonce"] != "n-1" || data["expires_at"] != "2026-01-01T12:10:00Z" {
		t.Fatalf("status %d, body %v", w.Code, body)
	}

	w, body = call(identity.Verifiers{})
	errs, _ := body["errors"].(map[string]any)
	if w.Code != http.StatusServiceUnavailable || errs["code"] != "provider_unavailable" {
		t.Fatalf("without Apple: status %d, body %v", w.Code, body)
	}
}
