package auth

import (
	"errors"
	"fmt"
	"os"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// Admin tokens are kept apart from app user tokens on every axis: their own
// secret, audience and issuer. A user token can therefore never be used on the
// admin API, and an admin token never on the app API.

const (
	adminAudience  = "swipee-admin"
	adminIssuer    = "swipee-admin-api"
	devAdminSecret = "dev-insecure-admin-secret-change-me"

	// AdminAccessTokenTTL is short: permissions and deactivation are checked on
	// every request anyway, and refresh tokens renew access.
	AdminAccessTokenTTL = 15 * time.Minute
	// AdminRefreshTokenTTL bounds how long a dashboard session can stay idle.
	AdminRefreshTokenTTL = 7 * 24 * time.Hour
)

// AdminClaims identifies an admin. Permissions are deliberately not in the
// token: they are loaded per request so a role change applies immediately.
type AdminClaims struct {
	jwt.RegisteredClaims
	// SessionID is the sign-in session the token belongs to, so revoking that
	// session also rejects its access tokens.
	SessionID string `json:"sid,omitempty"`
}

// AdminID returns the admin the token was issued to.
func (c *AdminClaims) AdminID() (uuid.UUID, error) {
	return uuid.Parse(c.Subject)
}

func adminSecret() []byte {
	if s := os.Getenv("ADMIN_JWT_SECRET"); s != "" {
		return []byte(s)
	}
	return []byte(devAdminSecret)
}

// ValidateAdminConfig is the admin counterpart of ValidateConfig.
func ValidateAdminConfig(appEnv string) error {
	if appEnv != "production" {
		return nil
	}
	secret := os.Getenv("ADMIN_JWT_SECRET")
	switch {
	case secret == "":
		return errors.New("ADMIN_JWT_SECRET must be set in production")
	case secret == devAdminSecret:
		return errors.New("ADMIN_JWT_SECRET is the development placeholder; set a real secret")
	case len(secret) < minSecretLength:
		return fmt.Errorf("ADMIN_JWT_SECRET is too short (%d characters); use at least %d", len(secret), minSecretLength)
	case secret == os.Getenv("JWT_SECRET"):
		return errors.New("ADMIN_JWT_SECRET must differ from JWT_SECRET")
	}
	return validateTOTPKey(appEnv)
}

// GenerateAdminAccessToken issues a short-lived access token for an admin.
func GenerateAdminAccessToken(adminID, sessionID uuid.UUID, now time.Time) (string, time.Time, error) {
	expiresAt := now.Add(AdminAccessTokenTTL)
	claims := &AdminClaims{SessionID: sessionID.String(), RegisteredClaims: jwt.RegisteredClaims{
		Subject:   adminID.String(),
		Audience:  jwt.ClaimStrings{adminAudience},
		Issuer:    adminIssuer,
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(expiresAt),
		ID:        uuid.NewString(),
	}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(adminSecret())
	return token, expiresAt, err
}

// ValidateAdminAccessToken checks signature, algorithm, audience, issuer and expiry.
func ValidateAdminAccessToken(tokenString string) (*AdminClaims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &AdminClaims{}, func(*jwt.Token) (interface{}, error) {
		return adminSecret(), nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithAudience(adminAudience),
		jwt.WithIssuer(adminIssuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*AdminClaims)
	if !ok || !token.Valid {
		return nil, errors.New("invalid token")
	}
	return claims, nil
}
