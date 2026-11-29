package adminsvc

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

// recoveryCodeCount is how many recovery codes an admin gets at a time.
const recoveryCodeCount = 10

// MFAChallenge is the second sign-in step: two-factor authentication is
// mandatory, so a correct password never opens a session by itself.
type MFAChallenge struct {
	Token     string
	ExpiresAt time.Time
	// SetupRequired: the admin has no 2FA yet and must set it up now.
	SetupRequired bool
}

// Login checks the credentials and returns the second step.
//
// The failed-attempt counter is only reset by a complete sign-in: otherwise
// someone who knows the password could reset it at will and keep guessing
// codes.
func (s *AuthService) Login(ctx context.Context, email, password string, meta ClientMeta) (*MFAChallenge, error) {
	admin, err := s.admins.GetByEmail(ctx, email)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		auth.CheckPasswordHash(password, dummyHash)
		return nil, ErrInvalidCredentials
	}
	if err != nil {
		return nil, err
	}

	now := s.now()
	if admin.LockedUntil != nil && admin.LockedUntil.After(now) {
		return nil, ErrAccountLocked
	}

	if !auth.CheckPasswordHash(password, admin.PasswordHash) {
		if locked, err := s.recordFailure(ctx, admin); err != nil {
			return nil, err
		} else if locked {
			return nil, ErrAccountLocked
		}
		return nil, ErrInvalidCredentials
	}

	// Checked after the password so an inactive account is not revealed to
	// someone who does not know its password.
	if !admin.IsActive {
		return nil, ErrAccountInactive
	}

	purpose := auth.MFAVerify
	if !admin.HasTwoFactor() {
		purpose = auth.MFASetup
	}
	token, exp, err := auth.GenerateAdminMFAToken(admin.ID, purpose, now)
	if err != nil {
		return nil, err
	}
	return &MFAChallenge{Token: token, ExpiresAt: exp, SetupRequired: purpose == auth.MFASetup}, nil
}

// SetupTwoFactor starts 2FA setup for an admin who has none: it returns the
// secret to scan. Until setup is confirmed, every call returns the same
// secret, also when calls arrive together (a double click, React running an
// effect twice): the page must never show a QR code other than the stored one.
func (s *AuthService) SetupTwoFactor(ctx context.Context, mfaToken string) (*auth.TOTPEnrollment, error) {
	admin, err := s.mfaAdmin(ctx, mfaToken, auth.MFASetup)
	if err != nil {
		return nil, err
	}
	// A concurrent call may store its secret between our read and our write;
	// then the stored one is read again and returned.
	for range 3 {
		if admin.HasTwoFactor() {
			return nil, ErrInvalidMFAToken
		}
		if admin.TOTPSecret != "" {
			pending, err := auth.DecryptTOTPSecret(admin.TOTPSecret)
			if err == nil {
				return auth.NewTOTPEnrollment(admin.Email, pending)
			}
			// Unreadable (e.g. ADMIN_TOTP_KEY changed): replace it below.
		}
		enrollment, err := auth.NewTOTPEnrollment(admin.Email, "")
		if err != nil {
			return nil, err
		}
		sealed, err := auth.EncryptTOTPSecret(enrollment.Secret)
		if err != nil {
			return nil, err
		}
		stored, err := s.admins.SetPendingTOTP(ctx, admin.ID, admin.TOTPSecret, sealed)
		if err != nil {
			return nil, err
		}
		if stored {
			return enrollment, nil
		}
		if admin, err = s.admins.GetByID(ctx, admin.ID); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("2FA setup: the pending secret keeps changing")
}

// ActivateTwoFactor confirms setup with a code from the authenticator, turns
// 2FA on and signs the admin in. The recovery codes are shown once.
func (s *AuthService) ActivateTwoFactor(ctx context.Context, mfaToken, code string, meta ClientMeta) (*Tokens, *Principal, []string, error) {
	admin, err := s.mfaAdmin(ctx, mfaToken, auth.MFASetup)
	if err != nil {
		return nil, nil, nil, err
	}
	if admin.HasTwoFactor() || admin.TOTPSecret == "" {
		return nil, nil, nil, fmt.Errorf("%w: start the setup first", ErrValidation)
	}
	if err := s.checkCode(ctx, admin, code); err != nil {
		return nil, nil, nil, err
	}

	codes, err := auth.NewRecoveryCodes(recoveryCodeCount)
	if err != nil {
		return nil, nil, nil, err
	}
	if err := s.admins.EnableTOTP(ctx, admin.ID, s.now(), hashCodes(codes)); err != nil {
		return nil, nil, nil, err
	}
	tokens, principal, err := s.completeLogin(ctx, admin, meta, "totp_setup")
	if err != nil {
		return nil, nil, nil, err
	}
	s.auditor.Record(ctx, Actor{Principal: principal, IP: meta.IP}, ActionTwoFactorEnable, "admin", admin.ID.String(), nil)
	return tokens, principal, codes, nil
}

// VerifyTwoFactor finishes a sign-in with a code from the authenticator or a
// recovery code. Wrong codes count towards the account lock, like passwords.
func (s *AuthService) VerifyTwoFactor(ctx context.Context, mfaToken, code, recoveryCode string, meta ClientMeta) (*Tokens, *Principal, error) {
	admin, err := s.mfaAdmin(ctx, mfaToken, auth.MFAVerify)
	if err != nil {
		return nil, nil, err
	}
	if !admin.HasTwoFactor() {
		// 2FA was reset after this step began.
		return nil, nil, ErrInvalidMFAToken
	}

	method := "totp"
	if strings.TrimSpace(recoveryCode) != "" {
		method = "recovery_code"
		ok, err := s.admins.UseRecoveryCode(ctx, admin.ID, auth.HashRecoveryCode(recoveryCode), s.now())
		if err != nil {
			return nil, nil, err
		}
		if !ok {
			return nil, nil, s.codeFailure(ctx, admin)
		}
	} else if err := s.checkCode(ctx, admin, code); err != nil {
		return nil, nil, err
	}
	return s.completeLogin(ctx, admin, meta, method)
}

// TwoFactorStatus is what the account page shows about 2FA.
type TwoFactorStatus struct {
	EnabledAt         *time.Time
	RecoveryCodesLeft int64
}

func (s *AuthService) TwoFactorStatus(ctx context.Context, adminID uuid.UUID) (*TwoFactorStatus, error) {
	admin, err := s.admins.GetByID(ctx, adminID)
	if err != nil {
		return nil, err
	}
	left, err := s.admins.CountUnusedRecoveryCodes(ctx, adminID)
	if err != nil {
		return nil, err
	}
	return &TwoFactorStatus{EnabledAt: admin.TOTPEnabledAt, RecoveryCodesLeft: left}, nil
}

// RegenerateRecoveryCodes replaces the signed-in admin's recovery codes. A
// current code from the authenticator is required, so a stolen session alone
// cannot mint new ones.
func (s *AuthService) RegenerateRecoveryCodes(ctx context.Context, actor Actor, code string) ([]string, error) {
	if actor.Principal == nil {
		return nil, ErrUnauthenticated
	}
	admin, err := s.admins.GetByID(ctx, actor.Principal.Admin.ID)
	if err != nil {
		return nil, err
	}
	if !admin.HasTwoFactor() {
		return nil, fmt.Errorf("%w: two-factor authentication is not set up", ErrValidation)
	}
	if err := s.checkCode(ctx, admin, code); err != nil {
		return nil, err
	}
	codes, err := auth.NewRecoveryCodes(recoveryCodeCount)
	if err != nil {
		return nil, err
	}
	if err := s.admins.ReplaceRecoveryCodes(ctx, admin.ID, hashCodes(codes)); err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionRecoveryCodesNew, "admin", admin.ID.String(), nil)
	return codes, nil
}

// mfaAdmin resolves the admin of an MFA token and checks they may still sign in.
func (s *AuthService) mfaAdmin(ctx context.Context, mfaToken string, purpose auth.MFAPurpose) (*entities.Admin, error) {
	id, got, err := auth.ValidateAdminMFAToken(mfaToken)
	if err != nil || got != purpose {
		return nil, ErrInvalidMFAToken
	}
	admin, err := s.admins.GetByID(ctx, id)
	if err != nil {
		return nil, ErrInvalidMFAToken
	}
	if !admin.IsActive {
		return nil, ErrAccountInactive
	}
	if admin.LockedUntil != nil && admin.LockedUntil.After(s.now()) {
		return nil, ErrAccountLocked
	}
	return admin, nil
}

// checkCode verifies a code against the admin's secret and spends its time
// step, so the same code cannot be used twice.
func (s *AuthService) checkCode(ctx context.Context, admin *entities.Admin, code string) error {
	secret, err := auth.DecryptTOTPSecret(admin.TOTPSecret)
	if err != nil {
		return err
	}
	step, ok := auth.MatchTOTP(secret, code, s.now())
	if !ok {
		return s.codeFailure(ctx, admin)
	}
	fresh, err := s.admins.ClaimTOTPStep(ctx, admin.ID, step)
	if err != nil {
		return err
	}
	if !fresh {
		return s.codeFailure(ctx, admin)
	}
	return nil
}

func (s *AuthService) codeFailure(ctx context.Context, admin *entities.Admin) error {
	locked, err := s.recordFailure(ctx, admin)
	if err != nil {
		return err
	}
	if locked {
		return ErrAccountLocked
	}
	return ErrInvalidMFACode
}

// recordFailure counts a wrong password or code and locks the account after
// maxFailedLogins in a row. It reports whether the account is now locked.
func (s *AuthService) recordFailure(ctx context.Context, admin *entities.Admin) (bool, error) {
	admin.FailedLoginCount++
	if admin.FailedLoginCount >= maxFailedLogins {
		until := s.now().Add(lockDuration)
		admin.LockedUntil = &until
		admin.FailedLoginCount = 0
	}
	if err := s.admins.Update(ctx, admin); err != nil {
		return false, err
	}
	return admin.LockedUntil != nil && admin.LockedUntil.After(s.now()), nil
}

// completeLogin opens a session once both factors are verified.
func (s *AuthService) completeLogin(ctx context.Context, admin *entities.Admin, meta ClientMeta, method string) (*Tokens, *Principal, error) {
	now := s.now()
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
	s.auditor.Record(ctx, Actor{Principal: principal, IP: meta.IP}, ActionLogin, "admin", admin.ID.String(), map[string]any{"method": method})
	return tokens, principal, nil
}

func hashCodes(codes []string) []string {
	out := make([]string, len(codes))
	for i, c := range codes {
		out[i] = auth.HashRecoveryCode(c)
	}
	return out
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
