package auth

import (
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestTOTPEnrollmentAndMatching(t *testing.T) {
	e, err := NewTOTPEnrollment("admin@example.test", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(e.URL, "otpauth://totp/") || !strings.Contains(e.URL, "issuer=Swipee") || len(e.QRPNG) == 0 {
		t.Fatalf("enrollment = %q (%d bytes of QR)", e.URL, len(e.QRPNG))
	}

	// Rebuilding from the same secret gives the same key, so setup can be
	// called twice without breaking the code the admin already scanned.
	again, err := NewTOTPEnrollment("admin@example.test", e.Secret)
	if err != nil || again.Secret != e.Secret || again.URL != e.URL {
		t.Fatalf("rebuilt enrollment differs: %v", err)
	}

	now := time.Unix(1_800_000_000, 0)
	code, _ := TOTPCode(e.Secret, now)
	step, ok := MatchTOTP(e.Secret, code, now)
	if !ok || step != now.Unix()/30 {
		t.Fatalf("current code: step %d ok %v", step, ok)
	}

	// The neighbouring codes pass (clock drift), older ones do not.
	prev, _ := TOTPCode(e.Secret, now.Add(-30*time.Second))
	if _, ok := MatchTOTP(e.Secret, prev, now); !ok {
		t.Error("the previous code was refused")
	}
	old, _ := TOTPCode(e.Secret, now.Add(-5*time.Minute))
	if _, ok := MatchTOTP(e.Secret, old, now); ok {
		t.Error("a code from 5 minutes ago was accepted")
	}
	for _, bad := range []string{"", "12345", "abcdef", "1234567"} {
		if _, ok := MatchTOTP(e.Secret, bad, now); ok {
			t.Errorf("%q was accepted", bad)
		}
	}
	// People paste codes with spaces.
	if _, ok := MatchTOTP(e.Secret, " "+code[:3]+" "+code[3:]+" ", now); !ok {
		t.Error("a code with spaces was refused")
	}
}

func TestTOTPSecretEncryption(t *testing.T) {
	t.Setenv("ADMIN_TOTP_KEY", strings.Repeat("k", 40))
	sealed, err := EncryptTOTPSecret("JBSWY3DPEHPK3PXP")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(sealed, "JBSWY3DPEHPK3PXP") {
		t.Fatal("the secret is stored in the clear")
	}
	again, _ := EncryptTOTPSecret("JBSWY3DPEHPK3PXP")
	if again == sealed {
		t.Fatal("encryption is deterministic (nonce reused)")
	}
	if got, err := DecryptTOTPSecret(sealed); err != nil || got != "JBSWY3DPEHPK3PXP" {
		t.Fatalf("decrypt = %q, %v", got, err)
	}

	t.Setenv("ADMIN_TOTP_KEY", strings.Repeat("x", 40))
	if _, err := DecryptTOTPSecret(sealed); err == nil {
		t.Fatal("a different key decrypted the secret")
	}
}

func TestRecoveryCodes(t *testing.T) {
	codes, err := NewRecoveryCodes(10)
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	shape := regexp.MustCompile(`^[A-Z2-7]{4}-[A-Z2-7]{4}-[A-Z2-7]{4}$`)
	for _, c := range codes {
		if !shape.MatchString(c) || seen[c] {
			t.Fatalf("code %q (dup=%v)", c, seen[c])
		}
		seen[c] = true
	}
	// Typed in lower case or without dashes, it is the same code.
	c := codes[0]
	if HashRecoveryCode(strings.ToLower(c)) != HashRecoveryCode(c) || HashRecoveryCode(strings.ReplaceAll(c, "-", " ")) != HashRecoveryCode(c) {
		t.Fatal("recovery code normalisation")
	}
}

func TestAdminMFAToken(t *testing.T) {
	t.Setenv("ADMIN_JWT_SECRET", strings.Repeat("a", 32))
	id := uuid.New()
	tok, _, err := GenerateAdminMFAToken(id, MFASetup, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	gotID, purpose, err := ValidateAdminMFAToken(tok)
	if err != nil || gotID != id || purpose != MFASetup {
		t.Fatalf("validate = %v %v %v", gotID, purpose, err)
	}
	// It is not an access token, and an access token is not an MFA token.
	if _, err := ValidateAdminAccessToken(tok); err == nil {
		t.Fatal("an MFA token was accepted as an access token")
	}
	access, _, _ := GenerateAdminAccessToken(id, uuid.New(), time.Now())
	if _, _, err := ValidateAdminMFAToken(access); err == nil {
		t.Fatal("an access token was accepted as an MFA token")
	}
	expired, _, _ := GenerateAdminMFAToken(id, MFAVerify, time.Now().Add(-10*time.Minute))
	if _, _, err := ValidateAdminMFAToken(expired); err == nil {
		t.Fatal("an expired MFA token was accepted")
	}
}

func TestProductionNeedsATOTPKey(t *testing.T) {
	t.Setenv("JWT_SECRET", strings.Repeat("u", 40))
	t.Setenv("ADMIN_JWT_SECRET", strings.Repeat("a", 40))

	t.Setenv("ADMIN_TOTP_KEY", "")
	if err := ValidateAdminConfig("production"); err == nil {
		t.Fatal("production started without ADMIN_TOTP_KEY")
	}
	t.Setenv("ADMIN_TOTP_KEY", strings.Repeat("a", 40))
	if err := ValidateAdminConfig("production"); err == nil {
		t.Fatal("ADMIN_TOTP_KEY equal to ADMIN_JWT_SECRET was accepted")
	}
	t.Setenv("ADMIN_TOTP_KEY", strings.Repeat("t", 40))
	if err := ValidateAdminConfig("production"); err != nil {
		t.Fatalf("a good key was refused: %v", err)
	}
	t.Setenv("ADMIN_TOTP_KEY", "")
	if err := ValidateAdminConfig("development"); err != nil {
		t.Fatalf("development needs no key: %v", err)
	}
}
