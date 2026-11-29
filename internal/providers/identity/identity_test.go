package identity

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/base64"
	"encoding/json"
	"errors"
	"math/big"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"google.golang.org/api/idtoken"
)

func TestGoogleChecksIssuerAndAudience(t *testing.T) {
	payload := func(iss, aud string) *idtoken.Payload {
		return &idtoken.Payload{Issuer: iss, Audience: aud, Subject: "g-1",
			Claims: map[string]any{"email": "Ana@Example.com", "email_verified": true, "name": "Ana"}}
	}
	verify := func(p *idtoken.Payload) (*Identity, error) {
		g := &googleVerifier{audiences: []string{"web-client"}, validate: func(context.Context, string) (*idtoken.Payload, error) { return p, nil }}
		return g.Verify(context.Background(), "t")
	}

	id, err := verify(payload("https://accounts.google.com", "web-client"))
	if err != nil {
		t.Fatal(err)
	}
	if id.Subject != "g-1" || id.Email != "ana@example.com" || !id.EmailVerified || id.Name != "Ana" {
		t.Fatalf("identity = %+v", id)
	}
	if _, err := verify(payload("https://evil.example", "web-client")); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("another issuer: err = %v", err)
	}
	if _, err := verify(payload("accounts.google.com", "someone-elses-app")); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("another app's token: err = %v", err)
	}
}

// memoryNonces is a NonceStore on the test's clock.
type memoryNonces struct {
	mu      sync.Mutex
	now     func() time.Time
	expires map[string]time.Time
	err     error
}

func newMemoryNonces(now func() time.Time) *memoryNonces {
	return &memoryNonces{now: now, expires: map[string]time.Time{}}
}

func (m *memoryNonces) Save(_ context.Context, nonce string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.expires[nonce] = m.now().Add(ttl)
	return nil
}

func (m *memoryNonces) Consume(_ context.Context, nonce string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.err != nil {
		return false, m.err
	}
	exp, ok := m.expires[nonce]
	delete(m.expires, nonce)
	return ok && m.now().Before(exp), nil
}

// appleFixture signs tokens with a key it publishes as Apple's key set.
type appleFixture struct {
	key    *rsa.PrivateKey
	v      *appleVerifier
	nonces *memoryNonces
	now    time.Time
}

func newAppleFixture(t *testing.T) *appleFixture {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]any{"keys": []map[string]string{{
			"kid": "k1", "kty": "RSA",
			"n": base64.RawURLEncoding.EncodeToString(key.N.Bytes()),
			"e": base64.RawURLEncoding.EncodeToString(big.NewInt(int64(key.E)).Bytes()),
		}}})
	}))
	t.Cleanup(srv.Close)
	f := &appleFixture{key: key, now: time.Now()}
	f.nonces = newMemoryNonces(func() time.Time { return f.now })
	f.v = NewApple([]string{"app.swipee"}, f.nonces).(*appleVerifier)
	f.v.keysURL = srv.URL
	f.v.now = func() time.Time { return f.now }
	return f
}

// nonce issues a nonce the way the app gets one.
func (f *appleFixture) nonce(t *testing.T) string {
	t.Helper()
	n, err := Verifiers{Apple: f.v}.IssueNonce(context.Background(), Apple)
	if err != nil {
		t.Fatal(err)
	}
	return n.Value
}

func (f *appleFixture) token(t *testing.T, key *rsa.PrivateKey, claims jwt.MapClaims) string {
	t.Helper()
	tok := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	tok.Header["kid"] = "k1"
	s, err := tok.SignedString(key)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func appleClaimsFor(aud, nonce string) jwt.MapClaims {
	return jwt.MapClaims{
		"iss": appleIssuer, "aud": aud, "sub": "a-1",
		"exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(),
		"email": "x1@privaterelay.appleid.com", "email_verified": "true", "is_private_email": "true",
		"nonce": nonce, "nonce_supported": true,
	}
}

func TestAppleVerifiesAgainstPublishedKeys(t *testing.T) {
	f := newAppleFixture(t)
	ctx := context.Background()

	id, err := f.v.Verify(ctx, f.token(t, f.key, appleClaimsFor("app.swipee", f.nonce(t))))
	if err != nil {
		t.Fatal(err)
	}
	if id.Subject != "a-1" || !id.EmailVerified || !id.PrivateRelay || id.Email != "x1@privaterelay.appleid.com" {
		t.Fatalf("identity = %+v", id)
	}

	if _, err := f.v.Verify(ctx, f.token(t, f.key, appleClaimsFor("someone-elses-app", f.nonce(t)))); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("another app's token: err = %v", err)
	}

	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := f.v.Verify(ctx, f.token(t, other, appleClaimsFor("app.swipee", f.nonce(t)))); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("token signed with another key: err = %v", err)
	}

	expired := appleClaimsFor("app.swipee", f.nonce(t))
	expired["exp"] = time.Now().Add(-time.Minute).Unix()
	if _, err := f.v.Verify(ctx, f.token(t, f.key, expired)); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired token: err = %v", err)
	}
}

func TestAppleTokenSignsInOnceWithAnIssuedNonce(t *testing.T) {
	f := newAppleFixture(t)
	ctx := context.Background()
	verify := func(nonce string) error {
		_, err := f.v.Verify(ctx, f.token(t, f.key, appleClaimsFor("app.swipee", nonce)))
		return err
	}

	nonce := f.nonce(t)
	if len(nonce) < 22 { // 128 bits in base64url
		t.Fatalf("nonce %q is too short", nonce)
	}
	if err := verify(nonce); err != nil {
		t.Fatalf("issued nonce: %v", err)
	}
	if err := verify(nonce); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("replayed token: err = %v, want ErrInvalidToken", err)
	}
	if err := verify(""); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("token without a nonce: err = %v, want ErrInvalidToken", err)
	}
	if err := verify("not-issued-here"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("unknown nonce: err = %v, want ErrInvalidToken", err)
	}

	// A nonce left unused past NonceTTL, in an otherwise valid token.
	stale := f.nonce(t)
	f.now = f.now.Add(NonceTTL + time.Second)
	late := appleClaimsFor("app.swipee", stale)
	late["exp"] = f.now.Add(time.Minute).Unix()
	if _, err := f.v.Verify(ctx, f.token(t, f.key, late)); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired nonce: err = %v, want ErrInvalidToken", err)
	}
	f.now = time.Now()

	// A token refused for another reason leaves its nonce for the real one.
	kept := f.nonce(t)
	if _, err := f.v.Verify(ctx, f.token(t, f.key, appleClaimsFor("someone-elses-app", kept))); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("another app's token: err = %v", err)
	}
	if err := verify(kept); err != nil {
		t.Fatalf("nonce of a refused token: %v", err)
	}
}

func TestNoncesAreUniqueAndExpire(t *testing.T) {
	f := newAppleFixture(t)
	n, err := f.v.IssueNonce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := n.ExpiresAt.Sub(f.now); got != NonceTTL {
		t.Fatalf("expires in %v, want %v", got, NonceTTL)
	}
	if _, err := base64.RawURLEncoding.DecodeString(n.Value); err != nil {
		t.Fatalf("nonce %q is not URL-safe base64: %v", n.Value, err)
	}
	if other := f.nonce(t); other == n.Value {
		t.Fatal("two nonces are the same")
	}
}

// A store that cannot answer is the server's failure, not a bad token.
func TestNonceStoreFailureIsNotAnInvalidToken(t *testing.T) {
	f := newAppleFixture(t)
	nonce := f.nonce(t)
	f.nonces.err = errors.New("redis down")
	_, err := f.v.Verify(context.Background(), f.token(t, f.key, appleClaimsFor("app.swipee", nonce)))
	if err == nil || errors.Is(err, ErrInvalidToken) {
		t.Fatalf("err = %v, want a store error", err)
	}
}

func TestVerifiersWithoutConfiguration(t *testing.T) {
	if _, err := (Verifiers{}).Verify(context.Background(), Google, "t"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
	if _, err := (Verifiers{}).IssueNonce(context.Background(), Apple); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nonce without Apple: err = %v, want ErrNotConfigured", err)
	}
	// Google's tokens carry no nonce of ours.
	google := Verifiers{Google: &googleVerifier{}}
	if _, err := google.IssueNonce(context.Background(), Google); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("nonce for Google: err = %v, want ErrNotConfigured", err)
	}
}
