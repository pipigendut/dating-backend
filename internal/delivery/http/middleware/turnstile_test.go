package middleware

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/providers/turnstile"
)

type fakeVerifier struct {
	err           error
	token, remote string
}

func (f *fakeVerifier) Verify(_ context.Context, token, remoteIP string) error {
	f.token, f.remote = token, remoteIP
	return f.err
}

func turnstileRequest(mw gin.HandlerFunc, token string) *httptest.ResponseRecorder {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	_ = r.SetTrustedProxies(nil)
	r.POST("/login", mw, func(c *gin.Context) { c.Status(http.StatusOK) })
	req := httptest.NewRequest(http.MethodPost, "/login", nil)
	req.RemoteAddr = "203.0.113.7:4000"
	if token != "" {
		req.Header.Set(turnstile.Header, token)
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func errorCode(t *testing.T, w *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Errors struct {
			Code string `json:"code"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
		t.Fatalf("body %q: %v", w.Body.String(), err)
	}
	return body.Errors.Code
}

func TestRequireTurnstile(t *testing.T) {
	t.Run("a good token goes through, checked with the client's address", func(t *testing.T) {
		v := &fakeVerifier{}
		w := turnstileRequest(requireTurnstile(v), "tok")
		if w.Code != http.StatusOK {
			t.Fatalf("status = %d", w.Code)
		}
		if v.token != "tok" || v.remote != "203.0.113.7" {
			t.Fatalf("verified %q from %q", v.token, v.remote)
		}
	})

	for name, tc := range map[string]struct {
		err    error
		status int
		code   string
	}{
		"no token":        {turnstile.ErrMissing, http.StatusBadRequest, "captcha_required"},
		"a bad token":     {turnstile.ErrRejected, http.StatusForbidden, "captcha_failed"},
		"Cloudflare down": {fmt.Errorf("%w: timeout", turnstile.ErrUnavailable), http.StatusServiceUnavailable, "captcha_unavailable"},
	} {
		t.Run(name+" is refused", func(t *testing.T) {
			w := turnstileRequest(requireTurnstile(&fakeVerifier{err: tc.err}), "tok")
			if w.Code != tc.status || errorCode(t, w) != tc.code {
				t.Fatalf("got %d %s, want %d %s", w.Code, w.Body.String(), tc.status, tc.code)
			}
		})
	}

	t.Run("without a verifier everything goes through", func(t *testing.T) {
		if w := turnstileRequest(RequireTurnstile(nil), ""); w.Code != http.StatusOK {
			t.Fatalf("status = %d", w.Code)
		}
	})
}
