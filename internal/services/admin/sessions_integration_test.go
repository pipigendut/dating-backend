package adminsvc

import (
	"context"
	"errors"
	"testing"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
)

// signIn opens a session for a and returns its tokens and acting identity.
func (f *fixture) signIn(a *entities.Admin, userAgent string) (*Tokens, Actor) {
	f.t.Helper()
	tokens, principal, err := f.auth.Login(context.Background(), a.Email, testPassword, ClientMeta{IP: "10.0.0.1", UserAgent: userAgent})
	if err != nil {
		f.t.Fatalf("login: %v", err)
	}
	return tokens, Actor{Principal: principal}
}

func TestSessionsAreListedPerSignIn(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))

	laptop, me := f.signIn(a, "laptop")
	f.signIn(a, "phone")

	sessions, err := f.accounts.ListSessions(ctx, me, a.ID)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("sessions = %+v, %v; want two", sessions, err)
	}
	var current *Session
	for i := range sessions {
		if sessions[i].Current {
			if current != nil {
				t.Fatal("more than one session is marked current")
			}
			current = &sessions[i]
		}
	}
	if current == nil || current.UserAgent != "laptop" {
		t.Fatalf("current session = %+v, want the laptop", current)
	}

	// A refresh continues the same session rather than adding one.
	refreshed, err := f.auth.Refresh(ctx, laptop.RefreshToken, ClientMeta{UserAgent: "laptop"})
	if err != nil {
		t.Fatal(err)
	}
	after, _ := f.accounts.ListSessions(ctx, me, a.ID)
	if len(after) != 2 {
		t.Fatalf("after a refresh there are %d sessions, want 2", len(after))
	}
	principal, err := f.auth.Authenticate(ctx, refreshed.AccessToken)
	if err != nil || principal.SessionID != current.ID {
		t.Fatalf("refreshed token session = %v (%v), want %v", principal.SessionID, err, current.ID)
	}
	for _, s := range after {
		if s.ID == current.ID && !s.SignedInAt.Equal(current.SignedInAt) {
			t.Fatal("a refresh changed when the session signed in")
		}
	}
}

func TestRevokingASessionEndsItImmediately(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))

	laptop, me := f.signIn(a, "laptop")
	phone, phoneActor := f.signIn(a, "phone")

	if err := f.accounts.RevokeSession(ctx, me, a.ID, phoneActor.Principal.SessionID); err != nil {
		t.Fatal(err)
	}
	// Its access token is refused at once, not only after it expires.
	if _, err := f.auth.Authenticate(ctx, phone.AccessToken); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("revoked access token: err = %v", err)
	}
	if _, err := f.auth.Refresh(ctx, phone.RefreshToken, ClientMeta{}); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("revoked refresh token: err = %v", err)
	}
	// The revoked browser trying to refresh is not mistaken for token theft:
	// the other session keeps working.
	if _, err := f.auth.Refresh(ctx, laptop.RefreshToken, ClientMeta{}); err != nil {
		t.Fatalf("the remaining session was signed out: %v", err)
	}
	if err := f.accounts.RevokeSession(ctx, me, a.ID, phoneActor.Principal.SessionID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("revoking twice: err = %v", err)
	}
}

func TestRevokeOtherSessionsKeepsTheCurrentOne(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))

	laptop, me := f.signIn(a, "laptop")
	phone, _ := f.signIn(a, "phone")
	tablet, _ := f.signIn(a, "tablet")

	n, err := f.accounts.RevokeOtherSessions(ctx, me, a.ID)
	if err != nil || n != 2 {
		t.Fatalf("revoked %d, %v; want 2", n, err)
	}
	for _, tok := range []*Tokens{phone, tablet} {
		if _, err := f.auth.Authenticate(ctx, tok.AccessToken); err == nil {
			t.Fatal("another session still works")
		}
	}
	if _, err := f.auth.Authenticate(ctx, laptop.AccessToken); err != nil {
		t.Fatalf("the current session was signed out: %v", err)
	}

	// Signing out ends the access token too.
	if err := f.auth.Logout(ctx, laptop.RefreshToken); err != nil {
		t.Fatal(err)
	}
	if _, err := f.auth.Authenticate(ctx, laptop.AccessToken); err == nil {
		t.Fatal("the access token outlived sign-out")
	}
}

func TestOnlyASuperAdminCanSignOutASuperAdmin(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	super := f.admin(f.role(true))
	_, superSession := f.signIn(super, "browser")
	manager := f.actorFor(f.admin(f.role(false, rbac.AdminsView, rbac.AdminsManage)))

	if _, err := f.accounts.RevokeOtherSessions(ctx, manager, super.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a non-super signed out a super admin: err = %v", err)
	}
	if err := f.accounts.RevokeSession(ctx, manager, super.ID, superSession.Principal.SessionID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a non-super revoked a super admin's session: err = %v", err)
	}

	other := f.admin(f.role(false))
	f.signIn(other, "browser")
	n, err := f.accounts.RevokeOtherSessions(ctx, f.actorFor(super), other.ID)
	if err != nil || n != 1 {
		t.Fatalf("super signing another admin out: %d, %v", n, err)
	}
}
