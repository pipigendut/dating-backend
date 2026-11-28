package auth

import (
	"errors"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/google/uuid"
)

// A signup token carries a verified Google or Apple identity from the first
// sign-in to the end of onboarding, where the account is created. Provider ID
// tokens expire long before onboarding ends (Apple's after 10 minutes), so the
// app cannot send the provider's token again at that point. Its own audience
// keeps it from ever being accepted as an access token.

const (
	signupAudience = "swipee-signup"
	signupIssuer   = "swipee"
	// SignupTokenTTL is how long the user has to finish onboarding.
	SignupTokenTTL = 24 * time.Hour
)

// SignupIdentity is the verified identity a signup token carries.
type SignupIdentity struct {
	Provider string `json:"provider"`
	Subject  string `json:"provider_subject"`
	Email    string `json:"email"`
	Name     string `json:"name,omitempty"`
	Picture  string `json:"picture,omitempty"`
}

type signupClaims struct {
	jwt.RegisteredClaims
	Identity SignupIdentity `json:"identity"`
}

// GenerateSignupToken issues a signup token for id.
func GenerateSignupToken(id SignupIdentity, now time.Time) (string, time.Time, error) {
	exp := now.Add(SignupTokenTTL)
	claims := signupClaims{Identity: id, RegisteredClaims: jwt.RegisteredClaims{
		Audience:  jwt.ClaimStrings{signupAudience},
		Issuer:    signupIssuer,
		IssuedAt:  jwt.NewNumericDate(now),
		NotBefore: jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(exp),
		ID:        uuid.NewString(),
	}}
	token, err := jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(getSecretKey())
	return token, exp, err
}

// ValidateSignupToken returns the identity in a signup token.
func ValidateSignupToken(tokenString string) (*SignupIdentity, error) {
	token, err := jwt.ParseWithClaims(tokenString, &signupClaims{}, func(*jwt.Token) (any, error) {
		return getSecretKey(), nil
	},
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithAudience(signupAudience),
		jwt.WithIssuer(signupIssuer),
		jwt.WithExpirationRequired(),
	)
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*signupClaims)
	if !ok || !token.Valid || claims.Identity.Provider == "" || claims.Identity.Subject == "" || claims.Identity.Email == "" {
		return nil, errors.New("invalid signup token")
	}
	return &claims.Identity, nil
}
