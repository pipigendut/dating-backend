package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAdminTokenRoundTrip(t *testing.T) {
	t.Setenv("ADMIN_JWT_SECRET", strings.Repeat("a", 32))
	id, sid := uuid.New(), uuid.New()

	token, expiresAt, err := GenerateAdminAccessToken(id, sid, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if d := time.Until(expiresAt); d < 14*time.Minute || d > AdminAccessTokenTTL {
		t.Fatalf("expires in %v, want about %v", d, AdminAccessTokenTTL)
	}
	claims, err := ValidateAdminAccessToken(token)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := claims.AdminID(); got != id {
		t.Fatalf("admin id = %s, want %s", got, id)
	}
	if claims.SessionID != sid.String() {
		t.Fatalf("session id = %q, want %s", claims.SessionID, sid)
	}
}

// Admin and app tokens must never be interchangeable.
func TestAdminAndUserTokensAreNotInterchangeable(t *testing.T) {
	t.Setenv("JWT_SECRET", strings.Repeat("u", 32))
	t.Setenv("ADMIN_JWT_SECRET", strings.Repeat("a", 32))

	userToken, err := GenerateToken(uuid.New())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateAdminAccessToken(userToken); err == nil {
		t.Fatal("an app user token was accepted as an admin token")
	}

	adminToken, _, err := GenerateAdminAccessToken(uuid.New(), uuid.New(), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateToken(adminToken); err == nil {
		t.Fatal("an admin token was accepted as an app user token")
	}
}

func TestAdminTokenRejectsExpired(t *testing.T) {
	t.Setenv("ADMIN_JWT_SECRET", strings.Repeat("a", 32))
	token, _, err := GenerateAdminAccessToken(uuid.New(), uuid.New(), time.Now().Add(-time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateAdminAccessToken(token); err == nil {
		t.Fatal("an expired admin token was accepted")
	}
}

func TestValidateAdminConfig(t *testing.T) {
	strong := strings.Repeat("a", 32)
	cases := []struct {
		name, env, secret, userSecret string
		wantErr                       bool
	}{
		{"development without a secret", "development", "", "", false},
		{"production without a secret", "production", "", "", true},
		{"production with the placeholder", "production", devAdminSecret, "", true},
		{"production with a short secret", "production", "short", "", true},
		{"production reusing the app secret", "production", strong, strong, true},
		{"production with its own strong secret", "production", strong, strings.Repeat("u", 32), false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("ADMIN_JWT_SECRET", tc.secret)
			t.Setenv("JWT_SECRET", tc.userSecret)
			// The 2FA key is checked separately (TestProductionNeedsATOTPKey).
			t.Setenv("ADMIN_TOTP_KEY", strings.Repeat("t", 32))
			if err := ValidateAdminConfig(tc.env); (err != nil) != tc.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, tc.wantErr)
			}
		})
	}
}
