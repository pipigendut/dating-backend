// Package identity verifies the ID tokens that Google and Apple give the app
// when a user signs in with them. The server takes who the user is (subject
// and email) from a verified token only, never from what the app says.
//
// An Apple token is also accepted only once: it must carry a nonce the server
// issued for that sign-in (IssueNonce), which verifying it uses up.
package identity

import (
	"context"
	"errors"
	"os"
	"strings"
)

// Provider names a sign-in provider. They are stored in auth_providers.
type Provider string

const (
	Google Provider = "google"
	Apple  Provider = "apple"
)

// Providers lists every provider, in the order the app shows them.
var Providers = []Provider{Google, Apple}

var (
	// ErrInvalidToken: the token is malformed, expired, signed by someone else
	// or meant for another app.
	ErrInvalidToken = errors.New("invalid sign-in token")
	// ErrNotConfigured: the server has no client IDs for this provider.
	ErrNotConfigured = errors.New("sign-in provider is not configured")
)

// Identity is who a verified token says the user is.
type Identity struct {
	Provider Provider
	// Subject is the provider's stable ID for the user (the token's sub).
	Subject string
	// Email is lowercased. Empty when the provider did not share one.
	Email         string
	EmailVerified bool
	// PrivateRelay: Apple's Hide My Email address, not the user's own.
	PrivateRelay bool
	Name         string
	Picture      string
}

// Verifier checks one provider's ID tokens.
type Verifier interface {
	Verify(ctx context.Context, idToken string) (*Identity, error)
}

// Verifiers holds one verifier per configured provider.
type Verifiers map[Provider]Verifier

// Verify checks a token from provider.
func (v Verifiers) Verify(ctx context.Context, provider Provider, idToken string) (*Identity, error) {
	verifier, ok := v[provider]
	if !ok {
		return nil, ErrNotConfigured
	}
	return verifier.Verify(ctx, idToken)
}

// Known reports whether name is a provider this server knows.
func Known(name string) (Provider, bool) {
	for _, p := range Providers {
		if string(p) == name {
			return p, true
		}
	}
	return "", false
}

// NewFromEnv sets up the providers that have client IDs: GOOGLE_CLIENT_IDS
// (the OAuth client IDs whose tokens are accepted, usually the web client ID
// the app is configured with) and APPLE_CLIENT_IDS (the app's bundle ID, and
// the Services ID for the web). Both are comma-separated. Apple's tokens must
// carry a nonce saved in nonces.
func NewFromEnv(nonces NonceStore) Verifiers {
	v := Verifiers{}
	if ids := splitList(os.Getenv("GOOGLE_CLIENT_IDS")); len(ids) > 0 {
		v[Google] = NewGoogle(ids)
	}
	if ids := splitList(os.Getenv("APPLE_CLIENT_IDS")); len(ids) > 0 {
		v[Apple] = NewApple(ids, nonces)
	}
	return v
}

func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}
