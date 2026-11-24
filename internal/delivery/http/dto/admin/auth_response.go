package admindto

import (
	"time"
)

type TokenResponse struct {
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

type LoginResponse struct {
	TokenResponse
	Admin MeResponse `json:"admin"`
}

// MeResponse is the signed-in admin and what they may do.
type MeResponse struct {
	AdminResponse
	Permissions []string `json:"permissions"`
	IsSuper     bool     `json:"is_super"`
}

// MFAChallengeResponse is the answer to a correct password: two-factor
// authentication comes next (it is mandatory).
type MFAChallengeResponse struct {
	MFAToken  string    `json:"mfa_token"`
	ExpiresAt time.Time `json:"expires_at"`
	// SetupRequired: the admin has no 2FA yet and sets it up now.
	SetupRequired bool `json:"setup_required"`
}

// TwoFactorSetupResponse is a new secret to add to an authenticator app.
type TwoFactorSetupResponse struct {
	Secret     string `json:"secret"`      // for typing in by hand
	OtpauthURL string `json:"otpauth_url"` // what the QR code encodes
	QRCode     string `json:"qr_code"`     // data:image/png;base64,...
}

// TwoFactorActivateResponse signs the admin in and shows the recovery codes,
// once.
type TwoFactorActivateResponse struct {
	LoginResponse
	RecoveryCodes []string `json:"recovery_codes"`
}

type TwoFactorStatusResponse struct {
	EnabledAt         *time.Time `json:"enabled_at"`
	RecoveryCodesLeft int64      `json:"recovery_codes_left"`
}

type RecoveryCodesResponse struct {
	RecoveryCodes []string `json:"recovery_codes"`
}
