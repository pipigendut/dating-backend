// Package turnstile checks Cloudflare Turnstile tokens: the proof, made by the
// widget in the app, that a person and not a script sends a request. It guards
// the auth routes that scripts hammer (finding accounts, password guessing,
// emailing codes).
package turnstile

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Header carries the widget's token on a guarded request.
const Header = "X-Turnstile-Token"

const siteverifyURL = "https://challenges.cloudflare.com/turnstile/v0/siteverify"

// Turnstile's tokens are at most this long.
const maxTokenLength = 2048

var (
	// ErrMissing: the request has no token.
	ErrMissing = errors.New("security check missing")
	// ErrRejected: the token is wrong, expired or already used. The app
	// solves the check again and retries.
	ErrRejected = errors.New("security check failed")
	// ErrUnavailable: Cloudflare could not be asked, or refused the secret key.
	ErrUnavailable = errors.New("security check unavailable")
)

// IsTestSecret reports whether secret is one of Cloudflare's test secret keys,
// which pass, fail or spend every token whatever it is.
func IsTestSecret(secret string) bool {
	return len(secret) == 35 && secret[1:] == "x0000000000000000000000000000000AA" && strings.ContainsRune("123", rune(secret[0]))
}

// Verifier asks Cloudflare whether a token is good. Each token is good once.
type Verifier struct {
	secret string
	url    string
	client *http.Client
}

// New checks tokens with the widget's secret key.
func New(secret string) *Verifier {
	return &Verifier{secret: secret, url: siteverifyURL, client: &http.Client{Timeout: 10 * time.Second}}
}

type siteverifyResponse struct {
	Success    bool     `json:"success"`
	ErrorCodes []string `json:"error-codes"`
}

// Verify checks a token from the client at remoteIP. It returns ErrMissing,
// ErrRejected, or an error wrapping ErrUnavailable.
func (v *Verifier) Verify(ctx context.Context, token, remoteIP string) error {
	token = strings.TrimSpace(token)
	if token == "" {
		return ErrMissing
	}
	if len(token) > maxTokenLength {
		return ErrRejected
	}

	form := url.Values{"secret": {v.secret}, "response": {token}}
	if remoteIP != "" {
		form.Set("remoteip", remoteIP)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, v.url, strings.NewReader(form.Encode()))
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := v.client.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer func() { _ = res.Body.Close() }()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("%w: siteverify answered %d", ErrUnavailable, res.StatusCode)
	}
	var body siteverifyResponse
	if err := json.NewDecoder(res.Body).Decode(&body); err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	if body.Success {
		return nil
	}
	for _, code := range body.ErrorCodes {
		switch code {
		// Ours to fix, or Cloudflare's: not the user's token.
		case "missing-input-secret", "invalid-input-secret", "internal-error", "bad-request":
			return fmt.Errorf("%w: %s", ErrUnavailable, strings.Join(body.ErrorCodes, ","))
		}
	}
	return ErrRejected
}
