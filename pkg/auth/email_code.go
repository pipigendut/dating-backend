package auth

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// NewEmailCode returns a random 6-digit code.
func NewEmailCode() (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(1_000_000))
	if err != nil {
		return "", err
	}
	return fmt.Sprintf("%06d", n.Int64()), nil
}

// HashEmailCode is what is stored for a code: an HMAC keyed with the server
// secret, so a leaked table does not give the codes away (a plain hash of six
// digits is reversed by trying them all).
func HashEmailCode(email, purpose, code string) string {
	mac := hmac.New(sha256.New, getSecretKey())
	mac.Write([]byte("email-code\x00" + purpose + "\x00" + email + "\x00" + code))
	return hex.EncodeToString(mac.Sum(nil))
}

// EmailCodeMatches compares a code with a stored hash in constant time.
func EmailCodeMatches(email, purpose, code, hash string) bool {
	return hmac.Equal([]byte(HashEmailCode(email, purpose, code)), []byte(hash))
}

// An email token says "this address was proven with a code, for purpose":
// what an email sign-up presents after onboarding. Its own audience keeps it
// from ever being an access token.

const (
	emailTokenAudience = "swipee-email-verified"
	// EmailTokenTTL is how long the user has to finish onboarding.
	EmailTokenTTL = 24 * time.Hour
)

type emailTokenClaims struct {
	jwt.RegisteredClaims
	Email   string `json:"email"`
	Purpose string `json:"purpose"`
}

// GenerateEmailToken issues an email token.
func GenerateEmailToken(email, purpose string, now time.Time) (string, time.Time, error) {
	exp := now.Add(EmailTokenTTL)
	claims := emailTokenClaims{Email: email, Purpose: purpose, RegisteredClaims: jwt.RegisteredClaims{
		Audience:  jwt.ClaimStrings{emailTokenAudience},
		Issuer:    signupIssuer,
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
		ID:        uuid.NewString(),
	}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(getSecretKey())
	return token, exp, err
}

// ValidateEmailToken returns the address an email token proves for purpose.
func ValidateEmailToken(tokenString, purpose string) (string, error) {
	token, err := jwt.ParseWithClaims(tokenString, &emailTokenClaims{}, func(*jwt.Token) (any, error) {
		return getSecretKey(), nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithAudience(emailTokenAudience),
		jwt.WithIssuer(signupIssuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return "", err
	}
	claims, ok := token.Claims.(*emailTokenClaims)
	if !ok || !token.Valid || claims.Email == "" || claims.Purpose != purpose {
		return "", errors.New("invalid email token")
	}
	return claims.Email, nil
}
