package services

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// codeInbox catches the code emails.
type codeInbox struct{ codes map[string]string }

func (b *codeInbox) Send(_ context.Context, to, _, template, _ string, data any) error {
	b.codes[to+"/"+template] = data.(map[string]any)["Code"].(string)
	return nil
}

func (f *sessionFixture) withCodes(overrides ...map[string]string) *codeInbox {
	var ov map[string]string
	if len(overrides) > 0 {
		ov = overrides[0]
	}
	inbox := &codeInbox{codes: map[string]string{}}
	f.auth.WithEmailCodes(impl.NewEmailCodeRepository(f.db), inbox, newTestConfig(ov))
	return inbox
}

// rewindCode makes the latest code of email look older, past the resend wait.
func (f *sessionFixture) rewindCode(email string) {
	f.db.Exec("UPDATE email_codes SET created_at = created_at - interval '2 minutes' WHERE email = ?", email)
}

func TestEmailSignUpNeedsTheCode(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	inbox := f.withCodes()
	email := uniqueEmail("signup")

	// No sign-up without a verified email.
	_, _, _, err := f.auth.RegisterEmail(RegisterEmailDTO{Email: email, Password: "password123", Profile: profile(), Device: phone("p")})
	if !errors.Is(err, ErrEmailNotVerified) {
		t.Fatalf("without a token: err = %v", err)
	}
	other := uniqueEmail("someone-else")
	if _, _, _, err := f.auth.RegisterEmail(RegisterEmailDTO{Email: email, Password: "password123", EmailToken: emailToken(t, other), Profile: profile(), Device: phone("p")}); !errors.Is(err, ErrEmailNotVerified) {
		t.Fatalf("another address's token: err = %v", err)
	}

	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); err != nil {
		t.Fatal(err)
	}
	code := inbox.codes[email+"/sign_up_code"]
	if len(code) != 6 {
		t.Fatalf("code = %q", code)
	}
	var stored entities.EmailCode
	f.db.First(&stored, "email = ?", email)
	if stored.CodeHash == code || stored.CodeHash == "" {
		t.Fatal("the code is stored as it is")
	}

	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	if _, _, err := f.auth.VerifySignUpEmail(ctx, email, wrong); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("a wrong code: err = %v", err)
	}
	token, _, err := f.auth.VerifySignUpEmail(ctx, email, code)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.auth.VerifySignUpEmail(ctx, email, code); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("the same code twice: err = %v", err)
	}
	if _, _, _, err := f.auth.RegisterEmail(RegisterEmailDTO{Email: email, Password: "password123", EmailToken: token, Profile: profile(), Device: phone("p")}); err != nil {
		t.Fatal(err)
	}

	// The address has an account now: no more sign-up codes.
	f.rewindCode(email)
	_, err = f.auth.RequestEmailCode(ctx, email, entities.EmailCodeSignUp)
	methodsOf(t, err, ErrEmailRegistered)
}

func TestEmailCodeLimits(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	inbox := f.withCodes()
	email := uniqueEmail("limits")

	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); err != nil {
		t.Fatal(err)
	}
	var cooldown *EmailCodeCooldownError
	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); !errors.As(err, &cooldown) || cooldown.RetryAfter <= 0 {
		t.Fatalf("a second code at once: err = %v", err)
	}

	code := inbox.codes[email+"/sign_up_code"]
	wrong := "000000"
	if code == wrong {
		wrong = "111111"
	}
	for i := 0; i < EmailCodeMaxAttempts-1; i++ {
		if _, _, err := f.auth.VerifySignUpEmail(ctx, email, wrong); !errors.Is(err, ErrEmailCodeInvalid) {
			t.Fatalf("guess %d: err = %v", i+1, err)
		}
	}
	if _, _, err := f.auth.VerifySignUpEmail(ctx, email, wrong); !errors.Is(err, ErrEmailCodeAttempts) {
		t.Fatalf("the last guess: err = %v", err)
	}
	if _, _, err := f.auth.VerifySignUpEmail(ctx, email, code); !errors.Is(err, ErrEmailCodeAttempts) {
		t.Fatalf("the right code after too many guesses: err = %v", err)
	}

	// A new code replaces the old one.
	f.rewindCode(email)
	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.auth.VerifySignUpEmail(ctx, email, inbox.codes[email+"/sign_up_code"]); err != nil {
		t.Fatalf("a new code: %v", err)
	}

	// Expired.
	f.rewindCode(email)
	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); err != nil {
		t.Fatal(err)
	}
	f.db.Exec("UPDATE email_codes SET expires_at = ? WHERE email = ?", time.Now().Add(-time.Second), email)
	if _, _, err := f.auth.VerifySignUpEmail(ctx, email, inbox.codes[email+"/sign_up_code"]); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("an expired code: err = %v", err)
	}
}

func TestPasswordReset(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	inbox := f.withCodes()
	email := uniqueEmail("reset")
	u := f.registerWithPassword(email)
	refresh := f.signIn(u, phone("old-phone"))

	// Unknown addresses get the same answer, and no email.
	nobody := uniqueEmail("nobody")
	if _, err := f.auth.RequestEmailCode(ctx, nobody, entities.EmailCodePasswordReset); err != nil {
		t.Fatalf("an unknown address: %v", err)
	}
	if _, sent := inbox.codes[nobody+"/password_reset_code"]; sent {
		t.Fatal("a reset code went to an address without an account")
	}

	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodePasswordReset); err != nil {
		t.Fatal(err)
	}
	code := inbox.codes[email+"/password_reset_code"]
	if err := f.auth.ResetPassword(ctx, email, code, "new-password-1"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.auth.LoginEmail(LoginEmailDTO{Email: email, Password: "password123", Device: phone("p")}); !errors.Is(err, ErrWrongCredentials) {
		t.Fatalf("the old password: err = %v", err)
	}
	if _, _, _, err := f.auth.LoginEmail(LoginEmailDTO{Email: email, Password: "new-password-1", Device: phone("p")}); err != nil {
		t.Fatalf("the new password: %v", err)
	}
	if _, _, err := f.auth.RefreshToken(refresh, phone("old-phone")); err == nil {
		t.Fatal("a device signed in before the reset kept its session")
	}
	if err := f.auth.ResetPassword(ctx, email, code, "another-password"); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("the code again: err = %v", err)
	}

	// A sign-up code is no reset code.
	f.rewindCode(email)
	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodePasswordReset); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.auth.VerifySignUpEmail(ctx, email, inbox.codes[email+"/password_reset_code"]); !errors.Is(err, ErrEmailCodeInvalid) {
		t.Fatalf("a reset code used for sign-up: err = %v", err)
	}
}

func TestEmailCodeDailyLimitPerPurpose(t *testing.T) {
	ctx := context.Background()
	f := newSessionFixture(t)
	inbox := f.withCodes(map[string]string{
		ConfigMaxEmailSignUpCodesPerDay: "2",
		ConfigMaxEmailResetCodesPerDay:  "1",
	})
	email := uniqueEmail("daily-limit")

	// Sign-up allows 2 codes within 24h, then refuses the 3rd.
	for i := 0; i < 2; i++ {
		if i > 0 {
			f.rewindCode(email)
		}
		if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); err != nil {
			t.Fatalf("sign_up attempt %d: %v", i+1, err)
		}
	}
	f.rewindCode(email)
	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodeSignUp); !errors.Is(err, ErrEmailCodeDailyLimit) {
		t.Fatalf("sign_up over daily limit: err = %v, want ErrEmailCodeDailyLimit", err)
	}

	// Registering the account and asking for a password reset uses its own daily counter.
	code := inbox.codes[email+"/sign_up_code"]
	token, _, err := f.auth.VerifySignUpEmail(ctx, email, code)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := f.auth.RegisterEmail(RegisterEmailDTO{Email: email, Password: "password123", EmailToken: token, Profile: profile(), Device: phone("p")}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodePasswordReset); err != nil {
		t.Fatalf("first password_reset should have its own counter: %v", err)
	}
	f.rewindCode(email)
	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodePasswordReset); !errors.Is(err, ErrEmailCodeDailyLimit) {
		t.Fatalf("password_reset over daily limit: err = %v, want ErrEmailCodeDailyLimit", err)
	}

	// Codes older than 24h fall outside the window and allow a fresh request.
	f.db.Exec("UPDATE email_codes SET created_at = created_at - interval '25 hours' WHERE email = ? AND purpose = ?", email, entities.EmailCodePasswordReset)
	if _, err := f.auth.RequestEmailCode(ctx, email, entities.EmailCodePasswordReset); err != nil {
		t.Fatalf("password_reset after 24h window: %v", err)
	}
}
