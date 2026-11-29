package identity

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"time"
)

// NonceTTL is how long an issued nonce can be used: enough to open Apple's
// sheet or popup and sign in.
const NonceTTL = 10 * time.Minute

// NonceStore keeps the nonces the server issued until they are used or expire.
type NonceStore interface {
	// Save keeps nonce for ttl.
	Save(ctx context.Context, nonce string, ttl time.Duration) error
	// Consume removes nonce and reports whether it was there: issued, not
	// expired and not used before. It is atomic: of two requests with one
	// nonce, only one gets true.
	Consume(ctx context.Context, nonce string) (bool, error)
}

// Nonce is a single-use value the app passes to the provider's sign-in
// request. The provider copies it into the ID token, so a token is accepted
// once, and only when it was asked for through this server.
type Nonce struct {
	Value     string
	ExpiresAt time.Time
}

// NonceIssuer is a verifier whose tokens must carry a nonce it issued.
type NonceIssuer interface {
	IssueNonce(ctx context.Context) (*Nonce, error)
}

// IssueNonce issues a nonce for a sign-in with provider.
func (v Verifiers) IssueNonce(ctx context.Context, provider Provider) (*Nonce, error) {
	issuer, ok := v[provider].(NonceIssuer)
	if !ok {
		return nil, ErrNotConfigured
	}
	return issuer.IssueNonce(ctx)
}

// issueNonce saves a new random nonce (256 bits, URL-safe) in store.
func issueNonce(ctx context.Context, store NonceStore, now time.Time) (*Nonce, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return nil, err
	}
	n := &Nonce{Value: base64.RawURLEncoding.EncodeToString(b), ExpiresAt: now.Add(NonceTTL)}
	if err := store.Save(ctx, n.Value, NonceTTL); err != nil {
		return nil, fmt.Errorf("saving sign-in nonce: %w", err)
	}
	return n, nil
}

// consumeNonce takes a token's nonce claim back: a token without one, or with
// one the server did not issue or that was used, is invalid.
func consumeNonce(ctx context.Context, store NonceStore, nonce string) error {
	if nonce == "" {
		return fmt.Errorf("%w: no nonce", ErrInvalidToken)
	}
	ok, err := store.Consume(ctx, nonce)
	if err != nil {
		return fmt.Errorf("checking sign-in nonce: %w", err)
	}
	if !ok {
		return fmt.Errorf("%w: unknown or used nonce", ErrInvalidToken)
	}
	return nil
}
