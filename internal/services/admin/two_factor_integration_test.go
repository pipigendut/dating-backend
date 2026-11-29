package adminsvc

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/pkg/auth"
)

func TestTwoFactorSetupOnFirstSignIn(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))

	challenge, err := f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
	if err != nil || !challenge.SetupRequired {
		t.Fatalf("first sign-in: %+v, %v; want setup required", challenge, err)
	}
	// The password alone opens no session.
	var sessions int64
	f.db.Model(&entities.AdminSession{}).Where("admin_id = ?", a.ID).Count(&sessions)
	if sessions != 0 {
		t.Fatal("a session was opened before the second factor")
	}

	enrollment, err := f.auth.SetupTwoFactor(ctx, challenge.Token)
	if err != nil {
		t.Fatal(err)
	}
	// Asking again (a double click, a reload, React running an effect twice)
	// gives the same secret, so the QR code on screen stays valid.
	again, err := f.auth.SetupTwoFactor(ctx, challenge.Token)
	if err != nil || again.Secret != enrollment.Secret {
		t.Fatalf("second setup: secret changed (%v)", err)
	}
	// Stored encrypted, not as the secret itself.
	var stored entities.Admin
	f.db.First(&stored, "id = ?", a.ID)
	if stored.TOTPSecret == "" || strings.Contains(stored.TOTPSecret, enrollment.Secret) {
		t.Fatalf("stored secret %q", stored.TOTPSecret)
	}

	if _, _, _, err := f.auth.ActivateTwoFactor(ctx, challenge.Token, "000000", ClientMeta{}); !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("activating with a wrong code: err = %v", err)
	}
	code, _ := auth.TOTPCode(enrollment.Secret, time.Now())
	tokens, principal, recovery, err := f.auth.ActivateTwoFactor(ctx, challenge.Token, code, ClientMeta{})
	if err != nil || tokens == nil || principal.Admin.ID != a.ID || len(recovery) != recoveryCodeCount {
		t.Fatalf("activate: %v, %d recovery codes", err, len(recovery))
	}

	// From now on, sign-in asks for a code.
	next, err := f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
	if err != nil || next.SetupRequired {
		t.Fatalf("second sign-in: %+v, %v; want a code, not setup", next, err)
	}
	if _, err := f.auth.SetupTwoFactor(ctx, next.Token); !errors.Is(err, ErrInvalidMFAToken) {
		t.Fatalf("setting up again with a verify token: err = %v", err)
	}
}

// Setup calls that arrive together (React's dev mode runs the page's effect
// twice) all get the stored secret, so whichever QR code the page shows works.
func TestConcurrentTwoFactorSetupsAgree(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))
	challenge, err := f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
	if err != nil {
		t.Fatal(err)
	}

	const calls = 8
	secrets := make(chan string, calls)
	var wg sync.WaitGroup
	for range calls {
		wg.Add(1)
		go func() {
			defer wg.Done()
			e, err := f.auth.SetupTwoFactor(ctx, challenge.Token)
			if err != nil {
				t.Error(err)
				return
			}
			secrets <- e.Secret
		}()
	}
	wg.Wait()
	close(secrets)

	var stored entities.Admin
	f.db.First(&stored, "id = ?", a.ID)
	want, err := auth.DecryptTOTPSecret(stored.TOTPSecret)
	if err != nil {
		t.Fatal(err)
	}
	for s := range secrets {
		if s != want {
			t.Fatalf("a setup call returned %q, but %q is stored", s, want)
		}
	}
}

func TestTwoFactorCodes(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))
	if _, _, err := f.login(ctx, a.Email, testPassword, ClientMeta{}); err != nil {
		t.Fatal(err)
	}

	t.Run("a code works once", func(t *testing.T) {
		code := f.code(a.ID)
		ch, _ := f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
		if _, _, err := f.auth.VerifyTwoFactor(ctx, ch.Token, code, "", ClientMeta{}); err != nil {
			t.Fatal(err)
		}
		ch, _ = f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
		if _, _, err := f.auth.VerifyTwoFactor(ctx, ch.Token, code, "", ClientMeta{}); !errors.Is(err, ErrInvalidMFACode) {
			t.Fatalf("replayed code: err = %v", err)
		}
	})

	t.Run("tokens are checked", func(t *testing.T) {
		if _, _, err := f.auth.VerifyTwoFactor(ctx, "not-a-token", f.code(a.ID), "", ClientMeta{}); !errors.Is(err, ErrInvalidMFAToken) {
			t.Fatalf("garbage token: err = %v", err)
		}
		other := f.admin(f.role(false))
		ch, _ := f.auth.Login(ctx, other.Email, testPassword, ClientMeta{}) // a setup token
		if _, _, err := f.auth.VerifyTwoFactor(ctx, ch.Token, f.code(a.ID), "", ClientMeta{}); !errors.Is(err, ErrInvalidMFAToken) {
			t.Fatalf("a setup token used to verify: err = %v", err)
		}
	})

	f.db.Model(&entities.Admin{}).Where("id = ?", a.ID).Updates(map[string]any{"failed_login_count": 0, "locked_until": nil})
}

func TestRecoveryCodes(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))

	ch, _ := f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
	e, _ := f.auth.SetupTwoFactor(ctx, ch.Token)
	f.secrets[a.ID] = e.Secret
	_, principal, codes, err := f.auth.ActivateTwoFactor(ctx, ch.Token, f.code(a.ID), ClientMeta{})
	if err != nil {
		t.Fatal(err)
	}

	// A recovery code signs in once, typed however.
	ch, _ = f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
	if _, _, err := f.auth.VerifyTwoFactor(ctx, ch.Token, "", strings.ToLower(codes[0]), ClientMeta{}); err != nil {
		t.Fatalf("recovery code: %v", err)
	}
	ch, _ = f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
	if _, _, err := f.auth.VerifyTwoFactor(ctx, ch.Token, "", codes[0], ClientMeta{}); !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("a used recovery code: err = %v", err)
	}
	status, _ := f.auth.TwoFactorStatus(ctx, a.ID)
	if status.EnabledAt == nil || status.RecoveryCodesLeft != recoveryCodeCount-1 {
		t.Fatalf("status = %+v", status)
	}

	// New codes need a current code, and replace the old ones.
	me := Actor{Principal: principal}
	if _, err := f.auth.RegenerateRecoveryCodes(ctx, me, "000000"); !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("regenerating with a wrong code: err = %v", err)
	}
	fresh, err := f.auth.RegenerateRecoveryCodes(ctx, me, f.code(a.ID))
	if err != nil || len(fresh) != recoveryCodeCount {
		t.Fatalf("regenerate: %d, %v", len(fresh), err)
	}
	ch, _ = f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
	if _, _, err := f.auth.VerifyTwoFactor(ctx, ch.Token, "", codes[1], ClientMeta{}); !errors.Is(err, ErrInvalidMFACode) {
		t.Fatalf("an old recovery code still works: err = %v", err)
	}
}

func TestWrongCodesLockTheAccount(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))
	if _, _, err := f.login(ctx, a.Email, testPassword, ClientMeta{}); err != nil {
		t.Fatal(err)
	}

	// Signing in with the right password again does not reset the count, or
	// someone with the password could keep guessing codes.
	for i := 0; i < maxFailedLogins-1; i++ {
		ch, err := f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
		if err != nil {
			t.Fatalf("attempt %d: %v", i+1, err)
		}
		if _, _, err := f.auth.VerifyTwoFactor(ctx, ch.Token, "000000", "", ClientMeta{}); !errors.Is(err, ErrInvalidMFACode) {
			t.Fatalf("attempt %d: err = %v", i+1, err)
		}
	}
	ch, _ := f.auth.Login(ctx, a.Email, testPassword, ClientMeta{})
	if _, _, err := f.auth.VerifyTwoFactor(ctx, ch.Token, "000000", "", ClientMeta{}); !errors.Is(err, ErrAccountLocked) {
		t.Fatalf("the last wrong code: err = %v, want the account locked", err)
	}
	if _, _, err := f.auth.VerifyTwoFactor(ctx, ch.Token, f.code(a.ID), "", ClientMeta{}); !errors.Is(err, ErrAccountLocked) {
		t.Fatalf("a right code while locked: err = %v", err)
	}
}

func TestSuperAdminResetsTwoFactor(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	super := f.admin(f.role(true))
	superActor := f.actorFor(super)
	manager := f.actorFor(f.admin(f.role(false, rbac.AdminsView, rbac.AdminsManage)))
	target := f.admin(f.role(false))
	tokens, _, err := f.login(ctx, target.Email, testPassword, ClientMeta{})
	if err != nil {
		t.Fatal(err)
	}

	if err := f.accounts.ResetTwoFactor(ctx, manager, target.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a non-super reset 2FA: err = %v", err)
	}
	if err := f.accounts.ResetTwoFactor(ctx, superActor, super.ID); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a super admin reset their own 2FA: err = %v", err)
	}
	if err := f.accounts.ResetTwoFactor(ctx, superActor, target.ID); err != nil {
		t.Fatal(err)
	}

	// Signed out everywhere, and set up again on the next sign-in.
	if _, err := f.auth.Authenticate(ctx, tokens.AccessToken); err == nil {
		t.Fatal("the admin is still signed in after the reset")
	}
	ch, err := f.auth.Login(ctx, target.Email, testPassword, ClientMeta{})
	if err != nil || !ch.SetupRequired {
		t.Fatalf("after the reset: %+v, %v; want setup required", ch, err)
	}
	var codes int64
	f.db.Model(&entities.AdminRecoveryCode{}).Where("admin_id = ?", target.ID).Count(&codes)
	if codes != 0 {
		t.Fatalf("%d recovery codes survived the reset", codes)
	}
	var audited int64
	f.db.Model(&entities.AdminAuditLog{}).Where("action = ? AND target_id = ?", ActionTwoFactorReset, target.ID.String()).Count(&audited)
	if audited != 1 {
		t.Fatalf("reset audited %d times, want 1", audited)
	}
}

// Saving an admin loaded earlier must not undo a later 2FA change.
func TestUpdateLeavesTwoFactorAlone(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))
	stale, _ := adminRepo(f).GetByID(ctx, a.ID)

	if _, _, err := f.login(ctx, a.Email, testPassword, ClientMeta{}); err != nil {
		t.Fatal(err)
	}
	stale.Name = "Renamed"
	if err := adminRepo(f).Update(ctx, stale); err != nil {
		t.Fatal(err)
	}
	fresh, _ := adminRepo(f).GetByID(ctx, a.ID)
	if !fresh.HasTwoFactor() || fresh.TOTPLastStep == nil || fresh.Name != "Renamed" {
		t.Fatalf("after saving a stale copy: 2FA=%v step=%v name=%q", fresh.HasTwoFactor(), fresh.TOTPLastStep, fresh.Name)
	}
}

func adminRepo(f *fixture) repository.AdminRepository { return impl.NewAdminRepository(f.db) }
