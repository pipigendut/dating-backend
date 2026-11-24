package auth

import (
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

func TestValidateConfig(t *testing.T) {
	strong := strings.Repeat("k", 32)
	cases := []struct {
		name    string
		appEnv  string
		secret  string
		wantErr string
	}{
		{"development without a secret", "development", "", ""},
		{"development with the placeholder", "development", devSecret, ""},
		{"production without a secret", "production", "", "must be set"},
		{"production with the placeholder", "production", devSecret, "placeholder"},
		{"production with a short secret", "production", "short-secret", "too short"},
		{"production with a strong secret", "production", strong, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("JWT_SECRET", tc.secret)
			err := ValidateConfig(tc.appEnv)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("unexpected error: %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want one mentioning %q", err, tc.wantErr)
			}
		})
	}
}

func TestTokenRoundTrip(t *testing.T) {
	t.Setenv("JWT_SECRET", strings.Repeat("k", 32))
	userID := uuid.New()

	token, err := GenerateToken(userID)
	if err != nil {
		t.Fatal(err)
	}
	claims, err := ValidateToken(token)
	if err != nil || claims.UserID != userID {
		t.Fatalf("claims = %+v, err = %v", claims, err)
	}
}

func TestValidateTokenRejects(t *testing.T) {
	secret := strings.Repeat("k", 32)
	t.Setenv("JWT_SECRET", secret)
	userID := uuid.New()

	sign := func(method jwt.SigningMethod, key any, expires time.Time) string {
		claims := &Claims{UserID: userID, RegisteredClaims: jwt.RegisteredClaims{ExpiresAt: jwt.NewNumericDate(expires)}}
		token, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatal(err)
		}
		return token
	}
	inAnHour := time.Now().Add(time.Hour)

	cases := map[string]string{
		"a token signed with another secret": sign(jwt.SigningMethodHS256, []byte(strings.Repeat("x", 32)), inAnHour),
		"an expired token":                   sign(jwt.SigningMethodHS256, []byte(secret), time.Now().Add(-time.Minute)),
		"an unsigned token":                  sign(jwt.SigningMethodNone, jwt.UnsafeAllowNoneSignatureType, inAnHour),
		// Same secret, but not the algorithm this server issues.
		"a different signing algorithm": sign(jwt.SigningMethodHS512, []byte(secret), inAnHour),
		"garbage":                       "not.a.token",
	}
	for name, token := range cases {
		t.Run(name, func(t *testing.T) {
			if _, err := ValidateToken(token); err == nil {
				t.Fatal("token was accepted")
			}
		})
	}
}
