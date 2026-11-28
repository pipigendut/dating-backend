package services

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
	"github.com/pipigendut/dating-backend/pkg/auth"
)

// googleToken registers an ID token for a verified Google account.
func (f *sessionFixture) googleToken(sub, email string) string {
	token := "google-" + sub
	f.tokens[token] = &identity.Identity{Provider: identity.Google, Subject: sub, Email: email, EmailVerified: true, Name: "Ana"}
	return token
}

func uniqueEmail(name string) string {
	return fmt.Sprintf("%s-%s@example.test", name, uuid.NewString()[:8])
}

func profile() RegistrationProfile {
	return RegistrationProfile{FullName: "Ana", DateOfBirth: "1995-01-01"}
}

// emailToken is what verifying a sign-up code gives for email.
func emailToken(t *testing.T, email string) string {
	t.Helper()
	token, _, err := auth.GenerateEmailToken(normalizeEmail(email), string(entities.EmailCodeSignUp), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	return token
}

func (f *sessionFixture) registerWithPassword(email string) *entities.User {
	f.t.Helper()
	_, _, u, err := f.auth.RegisterEmail(RegisterEmailDTO{Email: email, Password: "password123", EmailToken: emailToken(f.t, email), Profile: profile(), Device: phone("p-" + email)})
	if err != nil {
		f.t.Fatalf("register %s: %v", email, err)
	}
	return u
}

func (f *sessionFixture) registerWithGoogle(sub, email string) *entities.User {
	f.t.Helper()
	ctx := context.Background()
	res, err := f.auth.ProviderSignIn(ctx, identity.Google, f.googleToken(sub, email), phone("g-"+sub))
	if err != nil {
		f.t.Fatal(err)
	}
	if res.Signup == nil {
		f.t.Fatalf("an unknown Google account signed in: %+v", res)
	}
	_, _, u, err := f.auth.ProviderRegister(ctx, identity.Google, ProviderRegisterDTO{SignupToken: res.Signup.Token, Profile: profile(), Device: phone("g-" + sub)})
	if err != nil {
		f.t.Fatal(err)
	}
	return u
}

func methodsOf(t *testing.T, err error, want error) []string {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	var me *SignInMethodsError
	if !errors.As(err, &me) {
		t.Fatalf("%v does not name the sign-in methods", err)
	}
	return me.Methods
}

func TestGoogleSignUpThenSignIn(t *testing.T) {
	f := newSessionFixture(t)
	ctx := context.Background()
	email := uniqueEmail("ana")
	u := f.registerWithGoogle("g-ana", email)
	if u.PasswordHash != nil {
		t.Fatal("a Google sign-up got a password")
	}

	res, err := f.auth.ProviderSignIn(ctx, identity.Google, f.googleToken("g-ana", email), phone("g-ana-2"))
	if err != nil {
		t.Fatal(err)
	}
	if res.User == nil || res.User.ID != u.ID || res.Token == "" {
		t.Fatalf("signing in again: %+v", res)
	}

	exists, methods, err := f.auth.CheckEmail(email)
	if err != nil || !exists || !reflect.DeepEqual(methods, []string{"google"}) {
		t.Fatalf("CheckEmail = %v %v %v", exists, methods, err)
	}
}

// One email, one account, whichever way it signed up first.
func TestOneAccountPerEmail(t *testing.T) {
	ctx := context.Background()

	t.Run("signed up with Google, then email sign-up and password login are refused with the way in", func(t *testing.T) {
		f := newSessionFixture(t)
		email := uniqueEmail("google-first")
		f.registerWithGoogle("g-1", email)

		_, _, _, err := f.auth.RegisterEmail(RegisterEmailDTO{Email: email, Password: "password123", EmailToken: emailToken(t, email), Profile: profile(), Device: phone("p")})
		if got := methodsOf(t, err, ErrEmailRegistered); !reflect.DeepEqual(got, []string{"google"}) {
			t.Fatalf("methods = %v", got)
		}
		_, _, _, err = f.auth.LoginEmail(LoginEmailDTO{Email: email, Password: "anything", Device: phone("p")})
		if got := methodsOf(t, err, ErrPasswordNotSet); !reflect.DeepEqual(got, []string{"google"}) {
			t.Fatalf("methods = %v", got)
		}
	})

	t.Run("signed up with a password, then Google is refused until connected in Settings", func(t *testing.T) {
		f := newSessionFixture(t)
		email := uniqueEmail("password-first")
		u := f.registerWithPassword(email)

		_, err := f.auth.ProviderSignIn(ctx, identity.Google, f.googleToken("g-2", email), phone("g"))
		if got := methodsOf(t, err, ErrProviderNotLinked); !reflect.DeepEqual(got, []string{"password"}) {
			t.Fatalf("methods = %v", got)
		}

		m, err := f.auth.LinkSignInProvider(ctx, u.ID, identity.Google, f.googleToken("g-2", email))
		if err != nil {
			t.Fatal(err)
		}
		if !m.HasPassword || len(m.Linked) != 1 || m.Linked[0].Provider != "google" || m.Linked[0].Email != email {
			t.Fatalf("after linking: %+v", m)
		}
		res, err := f.auth.ProviderSignIn(ctx, identity.Google, f.googleToken("g-2", email), phone("g"))
		if err != nil || res.User == nil || res.User.ID != u.ID {
			t.Fatalf("Google sign-in after linking: %+v %v", res, err)
		}
	})

	t.Run("emails match whatever their case", func(t *testing.T) {
		f := newSessionFixture(t)
		email := uniqueEmail("case")
		f.registerWithPassword("  " + string([]rune(email)[0]-32) + email[1:])
		exists, _, err := f.auth.CheckEmail(email)
		if err != nil || !exists {
			t.Fatalf("CheckEmail(%q) = %v %v", email, exists, err)
		}
		_, err = f.auth.ProviderSignIn(ctx, identity.Google, f.googleToken("g-case", email), phone("g"))
		methodsOf(t, err, ErrProviderNotLinked)
	})
}

func TestLinkingRules(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	email := uniqueEmail("linker")
	u := f.registerWithPassword(email)

	if _, err := f.auth.LinkSignInProvider(ctx, u.ID, identity.Google, f.googleToken("g-other", uniqueEmail("other"))); !errors.Is(err, ErrProviderEmailMismatch) {
		t.Fatalf("another email: err = %v", err)
	}

	f.tokens["unverified"] = &identity.Identity{Provider: identity.Google, Subject: "g-u", Email: email}
	if _, err := f.auth.LinkSignInProvider(ctx, u.ID, identity.Google, "unverified"); !errors.Is(err, ErrProviderEmailUnverified) {
		t.Fatalf("unverified email: err = %v", err)
	}
	if _, err := f.auth.ProviderSignIn(ctx, identity.Google, "unverified", phone("g")); !errors.Is(err, ErrProviderEmailUnverified) {
		t.Fatalf("unverified sign-in: err = %v", err)
	}

	// Apple's Hide My Email address stands in for the account's email.
	f.tokens["apple-relay"] = &identity.Identity{Provider: identity.Apple, Subject: "a-1", Email: "x1@privaterelay.appleid.com", EmailVerified: true, PrivateRelay: true}
	if _, err := f.auth.LinkSignInProvider(ctx, u.ID, identity.Apple, "apple-relay"); err != nil {
		t.Fatalf("linking Apple with Hide My Email: %v", err)
	}
	res, err := f.auth.ProviderSignIn(ctx, identity.Apple, "apple-relay", phone("a"))
	if err != nil || res.User == nil || res.User.ID != u.ID {
		t.Fatalf("Apple sign-in after linking: %+v %v", res, err)
	}

	// A provider account belongs to one user.
	other := f.registerWithPassword(uniqueEmail("second"))
	if _, err := f.auth.LinkSignInProvider(ctx, other.ID, identity.Apple, "apple-relay"); !errors.Is(err, ErrProviderLinkedElsewhere) {
		t.Fatalf("someone else's Apple account: err = %v", err)
	}

	if _, err := f.auth.UnlinkSignInProvider(ctx, u.ID, identity.Google); !errors.Is(err, ErrSignInMethodNotFound) {
		t.Fatalf("unlinking what is not linked: err = %v", err)
	}
	m, err := f.auth.UnlinkSignInProvider(ctx, u.ID, identity.Apple)
	if err != nil || len(m.Linked) != 0 {
		t.Fatalf("unlinking Apple: %+v %v", m, err)
	}
}

func TestTheLastSignInMethodStays(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	u := f.registerWithGoogle("g-only", uniqueEmail("only"))
	if _, err := f.auth.UnlinkSignInProvider(ctx, u.ID, identity.Google); !errors.Is(err, ErrLastSignInMethod) {
		t.Fatalf("err = %v, want ErrLastSignInMethod", err)
	}
}

func TestSignupTokenIsForItsProvider(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	res, err := f.auth.ProviderSignIn(ctx, identity.Google, f.googleToken("g-t", uniqueEmail("ticket")), phone("g"))
	if err != nil || res.Signup == nil {
		t.Fatalf("%+v %v", res, err)
	}
	dto := ProviderRegisterDTO{SignupToken: res.Signup.Token, Profile: profile(), Device: phone("g")}
	if _, _, _, err := f.auth.ProviderRegister(ctx, identity.Apple, dto); !errors.Is(err, ErrInvalidSignupToken) {
		t.Fatalf("a Google sign-up finished as Apple: err = %v", err)
	}
	if _, _, _, err := f.auth.ProviderRegister(ctx, identity.Google, ProviderRegisterDTO{SignupToken: "forged", Profile: profile(), Device: phone("g")}); !errors.Is(err, ErrInvalidSignupToken) {
		t.Fatalf("a forged sign-up: err = %v", err)
	}
	if _, _, _, err := f.auth.ProviderRegister(ctx, identity.Google, dto); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.auth.ProviderRegister(ctx, identity.Google, dto); !errors.Is(err, ErrEmailRegistered) {
		t.Fatalf("finishing the same sign-up twice: err = %v", err)
	}
}
