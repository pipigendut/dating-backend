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

	tokens, familyID, err := s.openSession(ctx, admin.ID, uuid.Nil, time.Time{}, meta)
	if err != nil {
		return nil, nil, err
	}
	principal := principalOf(admin)
	principal.SessionID = familyID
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

	if session.EndedAt != nil {
		// Signed out or revoked: nothing suspicious, the session is just over.
		return nil, ErrInvalidRefreshToken
	}
	if session.RevokedAt != nil {
		// A token that was already exchanged came back: assume it was stolen
		// and end every session of this admin.
		_, _ = s.admins.EndAllSessions(ctx, session.AdminID, uuid.Nil, now)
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
	tokens, _, err := s.openSession(ctx, admin.ID, session.FamilyID, session.SignedInAt, meta)
	return tokens, err
}

// Logout revokes the session behind a refresh token. Unknown tokens are ignored.
func (s *AuthService) Logout(ctx context.Context, refreshToken string) error {
	session, err := s.admins.GetSessionByHash(ctx, auth.HashToken(refreshToken))
	if err != nil {
		return nil
	}
	_, err = s.admins.EndSession(ctx, session.AdminID, session.FamilyID, s.now())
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
	// Checked first so a deactivated admin is told why.
	if !admin.IsActive {
		return nil, ErrAccountInactive
	}
	// Tokens issued before sessions were tracked carry no session id; they
	// expire within AdminAccessTokenTTL.
	var sessionID uuid.UUID
	if claims.SessionID != "" {
		if sessionID, err = uuid.Parse(claims.SessionID); err != nil {
			return nil, ErrUnauthenticated
		}
		ended, err := s.admins.IsSessionEnded(ctx, sessionID)
		if err != nil {
			return nil, err
		}
		if ended {
			return nil, ErrUnauthenticated
		}
	}
	principal := principalOf(admin)
	principal.SessionID = sessionID
	return principal, nil
}

// RevokeAll ends every session of an admin (after deactivation or a password reset).
func (s *AuthService) RevokeAll(ctx context.Context, adminID uuid.UUID) error {
	_, err := s.admins.EndAllSessions(ctx, adminID, uuid.Nil, s.now())
	return err
}

// openSession issues tokens. A sign-in starts a new session (familyID is
// uuid.Nil); a refresh continues the session it came from.
func (s *AuthService) openSession(ctx context.Context, adminID, familyID uuid.UUID, signedInAt time.Time, meta ClientMeta) (*Tokens, uuid.UUID, error) {
	now := s.now()
	if familyID == uuid.Nil {
		familyID, signedInAt = uuid.New(), now
	}
	access, accessExp, err := auth.GenerateAdminAccessToken(adminID, familyID, now)
	if err != nil {
		return nil, uuid.Nil, err
	}
	refresh, err := auth.GenerateRefreshToken()
	if err != nil {
		return nil, uuid.Nil, err
	}
	session := &entities.AdminSession{
		AdminID:    adminID,
		FamilyID:   familyID,
		SignedInAt: signedInAt,
		TokenHash:  auth.HashToken(refresh),
		ExpiresAt:  now.Add(auth.AdminRefreshTokenTTL),
		UserAgent:  truncate(meta.UserAgent, 500),
		IP:         truncate(meta.IP, 64),
	}
	if err := s.admins.CreateSession(ctx, session); err != nil {
		return nil, uuid.Nil, err
	}
	return &Tokens{
		AccessToken:      access,
		AccessExpiresAt:  accessExp,
		RefreshToken:     refresh,
		RefreshExpiresAt: session.ExpiresAt,
	}, familyID, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
