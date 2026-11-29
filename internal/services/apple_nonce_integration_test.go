package services

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
)

// nonceApple is a fake Apple: it issues nonces, and a token is accepted once,
// with a nonce it issued (as the real verifier does).
type nonceApple struct {
	mu     sync.Mutex
	issued map[string]bool
	// tokens maps a token to its identity and nonce claim.
	tokens map[string]appleToken
}

type appleToken struct {
	id    *identity.Identity
	nonce string
}

func newNonceApple() *nonceApple {
	return &nonceApple{issued: map[string]bool{}, tokens: map[string]appleToken{}}
}

func (a *nonceApple) IssueNonce(context.Context) (*identity.Nonce, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	n := uuid.NewString()
	a.issued[n] = true
	return &identity.Nonce{Value: n}, nil
}

func (a *nonceApple) Verify(_ context.Context, token string) (*identity.Identity, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	t, ok := a.tokens[token]
	if !ok || !a.issued[t.nonce] {
		return nil, identity.ErrInvalidToken
	}
	delete(a.issued, t.nonce)
	return t.id, nil
}

// token is what Apple returns for a request with nonce.
func (a *nonceApple) token(nonce, sub, email string) string {
	a.mu.Lock()
	defer a.mu.Unlock()
	token := "apple-" + uuid.NewString()
	a.tokens[token] = appleToken{id: &identity.Identity{Provider: identity.Apple, Subject: sub, Email: email, EmailVerified: true}, nonce: nonce}
	return token
}

// Sign-in and Settings' Connect each take an Apple token once, with a nonce
// the server issued for it.
func TestAppleTokensNeedAnIssuedNonce(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	apple := newNonceApple()
	f.auth.identities[identity.Apple] = apple
	nonce := func() string {
		t.Helper()
		n, err := f.auth.SignInNonce(ctx, identity.Apple)
		if err != nil {
			t.Fatal(err)
		}
		return n.Value
	}

	// Sign-up: the token signs in once.
	email := uniqueEmail("apple")
	first := apple.token(nonce(), "a-new", email)
	res, err := f.auth.ProviderSignIn(ctx, identity.Apple, first, phone("a-1"))
	if err != nil || res.Signup == nil {
		t.Fatalf("first sign-in: %+v %v", res, err)
	}
	if _, err := f.auth.ProviderSignIn(ctx, identity.Apple, first, phone("a-1")); !errors.Is(err, identity.ErrInvalidToken) {
		t.Fatalf("replayed sign-in: err = %v, want ErrInvalidToken", err)
	}
	if _, err := f.auth.ProviderSignIn(ctx, identity.Apple, apple.token("never-issued", "a-new", email), phone("a-1")); !errors.Is(err, identity.ErrInvalidToken) {
		t.Fatalf("unknown nonce: err = %v, want ErrInvalidToken", err)
	}

	// Connect from Settings.
	u := f.registerWithPassword(uniqueEmail("linker"))
	link := apple.token(nonce(), "a-link", *u.Email)
	if _, err := f.auth.LinkSignInProvider(ctx, u.ID, identity.Apple, link); err != nil {
		t.Fatalf("connecting Apple: %v", err)
	}
	if _, err := f.auth.UnlinkSignInProvider(ctx, u.ID, identity.Apple); err != nil {
		t.Fatal(err)
	}
	if _, err := f.auth.LinkSignInProvider(ctx, u.ID, identity.Apple, link); !errors.Is(err, identity.ErrInvalidToken) {
		t.Fatalf("replayed connect: err = %v, want ErrInvalidToken", err)
	}

	// The linked account then signs in with a fresh nonce.
	if _, err := f.auth.LinkSignInProvider(ctx, u.ID, identity.Apple, apple.token(nonce(), "a-link", *u.Email)); err != nil {
		t.Fatalf("connecting again: %v", err)
	}
	res, err = f.auth.ProviderSignIn(ctx, identity.Apple, apple.token(nonce(), "a-link", *u.Email), phone("a-2"))
	if err != nil || res.User == nil || res.User.ID != u.ID {
		t.Fatalf("signing in with the connected Apple ID: %+v %v", res, err)
	}
}

func TestSignInNonceNeedsAProviderThatIssuesThem(t *testing.T) {
	svc := NewAuthService(nil, nil, nil, nil, nil, identity.Verifiers{identity.Google: fakeTokens{}})
	for _, p := range []identity.Provider{identity.Google, identity.Apple} {
		if _, err := svc.SignInNonce(context.Background(), p); !errors.Is(err, identity.ErrNotConfigured) {
			t.Errorf("%s: err = %v, want ErrNotConfigured", p, err)
		}
	}
}
