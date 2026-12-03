package turnstile

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// fakeSiteverify answers like Cloudflare and records the last form it got.
func fakeSiteverify(t *testing.T, status int, body string) (*Verifier, *http.Request) {
	t.Helper()
	got := &http.Request{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		*got = *r
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	v := New("the-secret")
	v.url = srv.URL
	return v, got
}

func TestVerify(t *testing.T) {
	ctx := context.Background()

	t.Run("a good token passes, sent with the secret and the client's address", func(t *testing.T) {
		v, got := fakeSiteverify(t, http.StatusOK, `{"success":true}`)
		if err := v.Verify(ctx, "tok", "203.0.113.7"); err != nil {
			t.Fatalf("Verify: %v", err)
		}
		if got.PostForm.Get("secret") != "the-secret" || got.PostForm.Get("response") != "tok" || got.PostForm.Get("remoteip") != "203.0.113.7" {
			t.Fatalf("form sent: %v", got.PostForm)
		}
	})

	t.Run("no token is missing, without asking Cloudflare", func(t *testing.T) {
		v, got := fakeSiteverify(t, http.StatusOK, `{"success":true}`)
		if err := v.Verify(ctx, "  ", ""); !errors.Is(err, ErrMissing) {
			t.Fatalf("err = %v, want ErrMissing", err)
		}
		if got.Method != "" {
			t.Fatal("Cloudflare was asked")
		}
	})

	t.Run("an overlong token is rejected", func(t *testing.T) {
		v, _ := fakeSiteverify(t, http.StatusOK, `{"success":true}`)
		if err := v.Verify(ctx, strings.Repeat("a", maxTokenLength+1), ""); !errors.Is(err, ErrRejected) {
			t.Fatalf("err = %v, want ErrRejected", err)
		}
	})

	for name, tc := range map[string]struct {
		status int
		body   string
		want   error
	}{
		"a used token":           {http.StatusOK, `{"success":false,"error-codes":["timeout-or-duplicate"]}`, ErrRejected},
		"a forged token":         {http.StatusOK, `{"success":false,"error-codes":["invalid-input-response"]}`, ErrRejected},
		"a wrong secret key":     {http.StatusOK, `{"success":false,"error-codes":["invalid-input-secret"]}`, ErrUnavailable},
		"Cloudflare's own error": {http.StatusOK, `{"success":false,"error-codes":["internal-error"]}`, ErrUnavailable},
		"a server error":         {http.StatusBadGateway, `oops`, ErrUnavailable},
		"an unreadable answer":   {http.StatusOK, `oops`, ErrUnavailable},
	} {
		t.Run(name, func(t *testing.T) {
			v, _ := fakeSiteverify(t, tc.status, tc.body)
			if err := v.Verify(ctx, "tok", ""); !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}
		})
	}
}

func TestIsTestSecret(t *testing.T) {
	for secret, want := range map[string]bool{
		"1x0000000000000000000000000000000AA": true,
		"2x0000000000000000000000000000000AA": true,
		"3x0000000000000000000000000000000AA": true,
		"0x4AAAAAAABkMYinukE8nzYS_real-key":   false,
		"":                                    false,
	} {
		if got := IsTestSecret(secret); got != want {
			t.Errorf("IsTestSecret(%q) = %v, want %v", secret, got, want)
		}
	}
}
