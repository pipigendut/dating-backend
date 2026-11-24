package auth

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// After the password, an admin proves the second factor with an MFA token:
// a short-lived JWT that says "this admin passed the password step". Its own
// audience keeps it from ever being accepted as an access token.

const (
	adminMFAAudience = "swipee-admin-mfa"
	// AdminMFATokenTTL is how long the admin has to enter the code.
	AdminMFATokenTTL = 5 * time.Minute
)

// MFAPurpose says what the second step is.
type MFAPurpose string

const (
	MFAVerify MFAPurpose = "verify" // enter a code from the authenticator
	MFASetup  MFAPurpose = "setup"  // 2FA is not set up yet: enrol first
)

type adminMFAClaims struct {
	jwt.RegisteredClaims
	Purpose MFAPurpose `json:"purpose"`
}

// GenerateAdminMFAToken issues the token for the second step.
func GenerateAdminMFAToken(adminID uuid.UUID, purpose MFAPurpose, now time.Time) (string, time.Time, error) {
	exp := now.Add(AdminMFATokenTTL)
	claims := adminMFAClaims{Purpose: purpose, RegisteredClaims: jwt.RegisteredClaims{
		Subject:   adminID.String(),
		Audience:  jwt.ClaimStrings{adminMFAAudience},
		Issuer:    adminIssuer,
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
		ID:        uuid.NewString(),
	}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(adminSecret())
	return token, exp, err
}

// ValidateAdminMFAToken returns the admin and purpose of an MFA token.
func ValidateAdminMFAToken(tokenString string) (uuid.UUID, MFAPurpose, error) {
	token, err := jwt.ParseWithClaims(tokenString, &adminMFAClaims{}, func(*jwt.Token) (interface{}, error) {
		return adminSecret(), nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithAudience(adminMFAAudience),
		jwt.WithIssuer(adminIssuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return uuid.Nil, "", err
	}
	claims, ok := token.Claims.(*adminMFAClaims)
	if !ok || !token.Valid {
		return uuid.Nil, "", errors.New("invalid token")
	}
	id, err := uuid.Parse(claims.Subject)
	if err != nil {
		return uuid.Nil, "", err
	}
	if claims.Purpose != MFAVerify && claims.Purpose != MFASetup {
		return uuid.Nil, "", errors.New("unknown MFA purpose")
	}
	return id, claims.Purpose, nil
}
