package identity

import (
	"context"
	"fmt"
	"strings"

	"google.golang.org/api/idtoken"
)

var googleIssuers = []string{"accounts.google.com", "https://accounts.google.com"}

// googleVerifier checks Google ID tokens: signed by Google, unexpired, from
// Google's issuer and issued to one of our client IDs.
type googleVerifier struct {
	audiences []string
	// validate checks the signature and expiry; replaced in tests.
	validate func(ctx context.Context, token string) (*idtoken.Payload, error)
}

// NewGoogle accepts tokens issued to any of audiences.
func NewGoogle(audiences []string) Verifier {
	return &googleVerifier{
		audiences: audiences,
		// The audience is checked below against the whole list.
		validate: func(ctx context.Context, token string) (*idtoken.Payload, error) {
			return idtoken.Validate(ctx, token, "")
		},
	}
}

func (g *googleVerifier) Verify(ctx context.Context, token string) (*Identity, error) {
	p, err := g.validate(ctx, token)
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrInvalidToken, err)
	}
	if !contains(googleIssuers, p.Issuer) {
		return nil, fmt.Errorf("%w: issuer %q", ErrInvalidToken, p.Issuer)
	}
	if !contains(g.audiences, p.Audience) {
		return nil, fmt.Errorf("%w: audience %q", ErrInvalidToken, p.Audience)
	}
	if p.Subject == "" {
		return nil, fmt.Errorf("%w: no subject", ErrInvalidToken)
	}
	email, _ := p.Claims["email"].(string)
	name, _ := p.Claims["name"].(string)
	picture, _ := p.Claims["picture"].(string)
	return &Identity{
		Provider:      Google,
		Subject:       p.Subject,
		Email:         strings.ToLower(strings.TrimSpace(email)),
		EmailVerified: claimTrue(p.Claims["email_verified"]),
		Name:          name,
		Picture:       picture,
	}, nil
}

// claimTrue reads a boolean claim that providers send as true or "true".
func claimTrue(v any) bool {
	switch b := v.(type) {
	case bool:
		return b
	case string:
		return b == "true"
	}
	return false
}
