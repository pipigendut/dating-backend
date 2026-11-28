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

// appleFixture signs tokens with a key it publishes as Apple's key set.
type appleFixture struct {
	key *rsa.PrivateKey
	v   *appleVerifier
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
	v := NewApple([]string{"app.swipee"}).(*appleVerifier)
	v.keysURL = srv.URL
	return &appleFixture{key: key, v: v}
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

func appleClaimsFor(aud string) jwt.MapClaims {
	return jwt.MapClaims{
		"iss": appleIssuer, "aud": aud, "sub": "a-1",
		"exp": time.Now().Add(time.Minute).Unix(), "iat": time.Now().Unix(),
		"email": "x1@privaterelay.appleid.com", "email_verified": "true", "is_private_email": "true",
	}
}

func TestAppleVerifiesAgainstPublishedKeys(t *testing.T) {
	f := newAppleFixture(t)
	ctx := context.Background()

	id, err := f.v.Verify(ctx, f.token(t, f.key, appleClaimsFor("app.swipee")))
	if err != nil {
		t.Fatal(err)
	}
	if id.Subject != "a-1" || !id.EmailVerified || !id.PrivateRelay || id.Email != "x1@privaterelay.appleid.com" {
		t.Fatalf("identity = %+v", id)
	}

	if _, err := f.v.Verify(ctx, f.token(t, f.key, appleClaimsFor("someone-elses-app"))); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("another app's token: err = %v", err)
	}

	other, _ := rsa.GenerateKey(rand.Reader, 2048)
	if _, err := f.v.Verify(ctx, f.token(t, other, appleClaimsFor("app.swipee"))); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("token signed with another key: err = %v", err)
	}

	expired := appleClaimsFor("app.swipee")
	expired["exp"] = time.Now().Add(-time.Minute).Unix()
	if _, err := f.v.Verify(ctx, f.token(t, f.key, expired)); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("expired token: err = %v", err)
	}
}

func TestVerifiersWithoutConfiguration(t *testing.T) {
	if _, err := (Verifiers{}).Verify(context.Background(), Google, "t"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("err = %v, want ErrNotConfigured", err)
	}
}
