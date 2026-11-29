package identity

import (
	"context"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	appleIssuer  = "https://appleid.apple.com"
	appleKeysURL = "https://appleid.apple.com/auth/keys"
	// appleKeysTTL is how long Apple's public keys are cached. An unknown key
	// ID refetches them sooner (Apple rotates keys now and then).
	appleKeysTTL = 6 * time.Hour
)

// appleVerifier checks Sign in with Apple identity tokens against Apple's
// published keys. Each token must carry a nonce it issued (IssueNonce), which
// it takes back, so a token signs in once.
type appleVerifier struct {
	audiences []string
	nonces    NonceStore
	keysURL   string
	client    *http.Client
	now       func() time.Time

	mu      sync.Mutex
	keys    map[string]*rsa.PublicKey
	fetched time.Time
}

// NewApple accepts tokens issued to any of audiences (bundle IDs, Services
// IDs) whose nonce is one of nonces.
func NewApple(audiences []string, nonces NonceStore) Verifier {
	return &appleVerifier{
		audiences: audiences,
		nonces:    nonces,
		keysURL:   appleKeysURL,
		client:    &http.Client{Timeout: 10 * time.Second},
		now:       time.Now,
	}
}

type appleClaims struct {
	jwt.RegisteredClaims
	Email          string `json:"email"`
	EmailVerified  any    `json:"email_verified"`
	IsPrivateEmail any    `json:"is_private_email"`
	// Nonce is the nonce the app passed to Apple's request, as given.
	Nonce string `json:"nonce"`
}

// IssueNonce issues the nonce the app passes to Apple's request.
func (a *appleVerifier) IssueNonce(ctx context.Context) (*Nonce, error) {
	return issueNonce(ctx, a.nonces, a.now())
}

func (a *appleVerifier) Verify(ctx context.Context, token string) (*Identity, error) {
	claims := &appleClaims{}
	_, err := jwt.ParseWithClaims(token, claims, func(t *jwt.Token) (any, error) {
		kid, _ := t.Header["kid"].(string)
		return a.key(ctx, kid)
	},
		jwt.WithValidMethods([]string{"RS256"}),
		jwt.WithIssuer(appleIssuer),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(a.now),
	)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	audienceOK := false
	for _, aud := range claims.Audience {
		if contains(a.audiences, aud) {
			audienceOK = true
		}
	}
	if !audienceOK {
		return nil, fmt.Errorf("%w: audience %v", ErrInvalidToken, claims.Audience)
	}
	if claims.Subject == "" {
		return nil, fmt.Errorf("%w: no subject", ErrInvalidToken)
	}
	if err := consumeNonce(ctx, a.nonces, claims.Nonce); err != nil {
		return nil, err
	}
	return &Identity{
		Provider:      Apple,
		Subject:       claims.Subject,
		Email:         strings.ToLower(strings.TrimSpace(claims.Email)),
		EmailVerified: claimTrue(claims.EmailVerified),
		PrivateRelay:  claimTrue(claims.IsPrivateEmail),
		// Apple sends the name to the app only, on the first sign-in.
	}, nil
}

// key returns Apple's public key kid, fetching the key set when it is stale
// or does not have it.
func (a *appleVerifier) key(ctx context.Context, kid string) (*rsa.PublicKey, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if k, ok := a.keys[kid]; ok && a.now().Sub(a.fetched) < appleKeysTTL {
		return k, nil
	}
	keys, err := a.fetchKeys(ctx)
	if err != nil {
		if k, ok := a.keys[kid]; ok {
			return k, nil // Apple unreachable: keep using the key we had
		}
		return nil, err
	}
	a.keys, a.fetched = keys, a.now()
	if k, ok := keys[kid]; ok {
		return k, nil
	}
	return nil, fmt.Errorf("unknown Apple key %q", kid)
}

func (a *appleVerifier) fetchKeys(ctx context.Context) (map[string]*rsa.PublicKey, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, a.keysURL, nil)
	if err != nil {
		return nil, err
	}
	resp, err := a.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("fetching Apple keys: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("fetching Apple keys: status %d", resp.StatusCode)
	}
	var set struct {
		Keys []struct {
			Kid string `json:"kid"`
			Kty string `json:"kty"`
			N   string `json:"n"`
			E   string `json:"e"`
		} `json:"keys"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&set); err != nil {
		return nil, fmt.Errorf("reading Apple keys: %w", err)
	}
	keys := map[string]*rsa.PublicKey{}
	for _, k := range set.Keys {
		if k.Kty != "RSA" {
			continue
		}
		n, errN := base64.RawURLEncoding.DecodeString(k.N)
		e, errE := base64.RawURLEncoding.DecodeString(k.E)
		if errN != nil || errE != nil {
			continue
		}
		keys[k.Kid] = &rsa.PublicKey{N: new(big.Int).SetBytes(n), E: int(new(big.Int).SetBytes(e).Int64())}
	}
	if len(keys) == 0 {
		return nil, errors.New("apple published no usable keys")
	}
	return keys, nil
}
