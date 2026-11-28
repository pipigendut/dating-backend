package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strconv"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// devSecret signs tokens when JWT_SECRET is unset. It is public (it is in this
// repository), so it is only acceptable for local development; ValidateConfig
// makes the server refuse to start in production without a real secret.
const devSecret = "dev-insecure-secret-change-me"

// minSecretLength is the shortest JWT_SECRET accepted in production: 32 bytes,
// the size of the HS256 hash.
const minSecretLength = 32

// getSecretKey reads JWT_SECRET from env, falling back to devSecret.
func getSecretKey() []byte {
	secret := os.Getenv("JWT_SECRET")
	if secret == "" {
		secret = devSecret
	}
	return []byte(secret)
}

// ValidateConfig checks that tokens will be signed with a usable secret. Call
// it once at startup, after the environment is loaded. Anyone who knows the
// secret can mint a token for any user, so production must not run on a
// missing, default or short one.
func ValidateConfig(appEnv string) error {
	if appEnv != "production" {
		return nil
	}
	secret := os.Getenv("JWT_SECRET")
	switch {
	case secret == "":
		return errors.New("JWT_SECRET must be set in production")
	case secret == devSecret:
		return errors.New("JWT_SECRET is the development placeholder; set a real secret")
	case len(secret) < minSecretLength:
		return fmt.Errorf("JWT_SECRET is too short (%d characters); use at least %d, e.g. `openssl rand -hex 32`", len(secret), minSecretLength)
	}
	return nil
}

// getAccessTokenExpiry reads JWT_ACCESS_TOKEN_EXPIRY_MINUTES from env (default: 15)
func getAccessTokenExpiry() time.Duration {
	if v := os.Getenv("JWT_ACCESS_TOKEN_EXPIRY_MINUTES"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return time.Duration(n) * time.Minute
		}
	}
	return 15 * time.Minute
}

type Claims struct {
	UserID uuid.UUID `json:"user_id"`
	jwt.RegisteredClaims
}

func GenerateToken(userID uuid.UUID) (string, error) {
	claims := &Claims{
		UserID: userID,
		RegisteredClaims: jwt.RegisteredClaims{
			ExpiresAt: jwt.NewNumericDate(time.Now().Add(getAccessTokenExpiry())),
			IssuedAt:  jwt.NewNumericDate(time.Now()),
		},
	}

	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString(getSecretKey())
}

func ValidateToken(tokenString string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(token *jwt.Token) (interface{}, error) {
		return getSecretKey(), nil
	}, jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}))

	if err != nil {
		return nil, err
	}

	// Other tokens signed with this secret (signup tokens) carry an audience
	// and no user: they are never access tokens.
	if claims, ok := token.Claims.(*Claims); ok && token.Valid && claims.UserID != uuid.Nil && len(claims.Audience) == 0 {
		return claims, nil
	}

	return nil, errors.New("invalid token")
}

// GenerateRefreshToken creates a secure 32-byte cryptographically random hex string
func GenerateRefreshToken() (string, error) {
	b := make([]byte, 32)
	_, err := rand.Read(b)
	if err != nil {
		return "", err
	}
	return hex.EncodeToString(b), nil
}

// HashToken applies SHA-256 to a token to securely store it in the database
func HashToken(token string) string {
	hash := sha256.Sum256([]byte(token))
	return hex.EncodeToString(hash[:])
}
