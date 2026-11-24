package adminsvc

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/pkg/auth"
	"gorm.io/gorm"
)

const (
	// maxFailedLogins wrong passwords in a row lock the account for lockDuration.
	maxFailedLogins = 5
	lockDuration    = 15 * time.Minute
)

// dummyHash is compared against when the email is unknown, so a sign-in takes
// as long whether or not the account exists.
var dummyHash, _ = auth.HashPassword("not-a-real-password")

// Tokens is what a successful sign-in or refresh returns.
type Tokens struct {
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

// ClientMeta describes where a request came from.
type ClientMeta struct {
	IP        string
	UserAgent string
}

// AuthService signs admins in and out and authenticates requests.
//
// Access tokens are short-lived JWTs; refresh tokens are random, stored hashed,
// and rotated on every use. Presenting an already-used refresh token revokes
// every session of that admin, since it means the token was copied.
type AuthService struct {
	admins  repository.AdminRepository
	auditor *Auditor
	now     func() time.Time
}

func NewAuthService(admins repository.AdminRepository, auditor *Auditor) *AuthService {
	return &AuthService{admins: admins, auditor: auditor, now: time.Now}
}

// Login checks the credentials and opens a session.
func (s *AuthService) Login(ctx context.Context, email, password string, meta ClientMeta) (*Tokens, *Principal, error) {
	admin, err := s.admins.GetByEmail(ctx, email)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		auth.CheckPasswordHash(password, dummyHash)
		return nil, nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, nil, err
	}

	now := s.now()
	if admin.LockedUntil != nil && admin.LockedUntil.After(now) {
		return nil, nil, ErrAccountLocked
	}

	if !auth.CheckPasswordHash(password, admin.PasswordHash) {
		admin.FailedLoginCount++
		if admin.FailedLoginCount >= maxFailedLogins {
			until := now.Add(lockDuration)
			admin.LockedUntil = &until
			admin.FailedLoginCount = 0
		}
		if err := s.admins.Update(ctx, admin); err != nil {
			return nil, nil, err
		}
		if admin.LockedUntil != nil && admin.LockedUntil.After(now) {
			return nil, nil, ErrAccountLocked
		}
		return nil, nil, ErrInvalidCredentials
	}

	// Checked after the password so an inactive account is not revealed to
	// someone who does not know its password.
	if !admin.IsActive {
		return nil, nil, ErrAccountInactive
	}

	admin.FailedLoginCount = 0
	admin.LockedUntil = nil
	admin.LastLoginAt = &now
	if err := s.admins.Update(ctx, admin); err != nil {
		return nil, nil, err
	}

	tokens, err := s.openSession(ctx, admin.ID, meta)
	if err != nil {
		return nil, nil, err
	}
	principal := principalOf(admin)
	s.auditor.Record(ctx, Actor{Principal: principal, IP: meta.IP}, ActionLogin, "admin", admin.ID.String(), nil)
	return tokens, principal, nil
}

// Refresh exchanges a refresh token for new tokens.
func (s *AuthService) Refresh(ctx context.Context, refreshToken string, meta ClientMeta) (*Tokens, error) {
	session, err := s.admins.GetSessionByHash(ctx, auth.HashToken(refreshToken))
	if err != nil {
		return nil, ErrInvalidRefreshToken
	}
	now := s.now()

	if session.RevokedAt != nil {
		// A used or revoked token came back: assume it was stolen and end
		// every session of this admin.
		_ = s.admins.RevokeAllSessions(ctx, session.AdminID, now)
		return nil, ErrInvalidRefreshToken
	}
	if !session.ExpiresAt.After(now) {
		return nil, ErrInvalidRefreshToken
	}

	// Revoking first makes the token single-use even under concurrent requests.
	revoked, err := s.admins.RevokeSession(ctx, session.ID, now)
	if err != nil {
		return nil, err
	}
	if !revoked {
		return nil, ErrInvalidRefreshToken
	}

	admin, err := s.admins.GetByID(ctx, session.AdminID)
	if err != nil {
		return nil, ErrInvalidRefreshToken
	}
	if !admin.IsActive {
		return nil, ErrAccountInactive
	}
	return s.openSession(ctx, admin.ID, meta)
}

// Logout revokes the session behind a refresh token. Unknown tokens are ignored.
func (s *AuthService) Logout(ctx context.Context, refreshToken string) error {
	session, err := s.admins.GetSessionByHash(ctx, auth.HashToken(refreshToken))
	if err != nil {
		return nil
	}
	_, err = s.admins.RevokeSession(ctx, session.ID, s.now())
	return err
}

// Authenticate validates an access token and loads the admin's current
// permissions. Deactivation and role changes therefore apply on the next request.
func (s *AuthService) Authenticate(ctx context.Context, accessToken string) (*Principal, error) {
	claims, err := auth.ValidateAdminAccessToken(accessToken)
	if err != nil {
		return nil, ErrUnauthenticated
	}
	id, err := claims.AdminID()
	if err != nil {
		return nil, ErrUnauthenticated
	}
	admin, err := s.admins.GetByID(ctx, id)
	if err != nil {
		return nil, ErrUnauthenticated
	}
	if !admin.IsActive {
		return nil, ErrAccountInactive
	}
	return principalOf(admin), nil
}

// RevokeAll ends every session of an admin (after deactivation or a password reset).
func (s *AuthService) RevokeAll(ctx context.Context, adminID uuid.UUID) error {
	return s.admins.RevokeAllSessions(ctx, adminID, s.now())
}

func (s *AuthService) openSession(ctx context.Context, adminID uuid.UUID, meta ClientMeta) (*Tokens, error) {
	now := s.now()
	access, accessExp, err := auth.GenerateAdminAccessToken(adminID, now)
	if err != nil {
		return nil, err
	}
	refresh, err := auth.GenerateRefreshToken()
	if err != nil {
		return nil, err
	}
	session := &entities.AdminSession{
		AdminID:   adminID,
		TokenHash: auth.HashToken(refresh),
		ExpiresAt: now.Add(auth.AdminRefreshTokenTTL),
		UserAgent: truncate(meta.UserAgent, 500),
		IP:        truncate(meta.IP, 64),
	}
	if err := s.admins.CreateSession(ctx, session); err != nil {
		return nil, err
	}
	return &Tokens{
		AccessToken:      access,
		AccessExpiresAt:  accessExp,
		RefreshToken:     refresh,
		RefreshExpiresAt: session.ExpiresAt,
	}, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
