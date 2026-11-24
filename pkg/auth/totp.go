package auth

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base32"
	"encoding/base64"
	"errors"
	"fmt"
	"image/png"
	"os"
	"strings"
	"time"

	"github.com/pquerna/otp"
	"github.com/pquerna/otp/totp"
)

// Admin two-factor authentication: time-based one-time passwords (RFC 6238),
// the 6-digit codes of Google Authenticator, Authy, 1Password and the like.

const (
	totpIssuer = "Swipee Admin"
	totpPeriod = 30 // seconds per code
	// totpSkew accepts the previous and next code too, for clock drift.
	totpSkew = 1

	devTOTPKey = "dev-insecure-totp-key-change-me-0000"
)

// TOTPEnrollment is a new secret for an admin to add to their authenticator.
type TOTPEnrollment struct {
	Secret string // base32, for typing in by hand
	URL    string // otpauth:// URL, what the QR code encodes
	QRPNG  []byte // the QR code as a PNG image
}

// NewTOTPEnrollment creates a secret for accountName (the admin's email).
// With existingSecret (base32) it rebuilds the enrollment for that secret
// instead, so setting up twice shows the same QR code.
func NewTOTPEnrollment(accountName, existingSecret string) (*TOTPEnrollment, error) {
	opts := totp.GenerateOpts{
		Issuer:      totpIssuer,
		AccountName: accountName,
		Period:      totpPeriod,
		Digits:      otp.DigitsSix,
		Algorithm:   otp.AlgorithmSHA1, // what every authenticator app supports
	}
	if existingSecret != "" {
		raw, err := base32.StdEncoding.WithPadding(base32.NoPadding).DecodeString(strings.ToUpper(existingSecret))
		if err != nil {
			return nil, fmt.Errorf("existing TOTP secret: %w", err)
		}
		opts.Secret = raw
	}
	key, err := totp.Generate(opts)
	if err != nil {
		return nil, err
	}
	img, err := key.Image(256, 256)
	if err != nil {
		return nil, err
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return &TOTPEnrollment{Secret: key.Secret(), URL: key.URL(), QRPNG: buf.Bytes()}, nil
}

// MatchTOTP checks a code against a secret and returns the time step it
// belongs to. Callers must refuse a step at or below the last one used, so a
// code cannot be replayed.
func MatchTOTP(secret, code string, now time.Time) (step int64, ok bool) {
	code = strings.ReplaceAll(strings.TrimSpace(code), " ", "")
	if len(code) != 6 {
		return 0, false
	}
	current := now.Unix() / totpPeriod
	for delta := -totpSkew; delta <= totpSkew; delta++ {
		s := current + int64(delta)
		want, err := totp.GenerateCodeCustom(secret, time.Unix(s*totpPeriod, 0), totp.ValidateOpts{
			Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1,
		})
		if err == nil && subtleEqual(want, code) {
			return s, true
		}
	}
	return 0, false
}

// TOTPCode returns the current code for a secret (tests and tooling).
func TOTPCode(secret string, at time.Time) (string, error) {
	return totp.GenerateCodeCustom(secret, at, totp.ValidateOpts{Period: totpPeriod, Digits: otp.DigitsSix, Algorithm: otp.AlgorithmSHA1})
}

func subtleEqual(a, b string) bool {
	if len(a) != len(b) {
		return false
	}
	var diff byte
	for i := 0; i < len(a); i++ {
		diff |= a[i] ^ b[i]
	}
	return diff == 0
}

// --- secret encryption -------------------------------------------------------

// TOTP secrets are stored encrypted (AES-256-GCM) with ADMIN_TOTP_KEY, so a
// database dump alone does not give away anyone's second factor.

func totpKey() []byte {
	k := os.Getenv("ADMIN_TOTP_KEY")
	if k == "" {
		k = devTOTPKey
	}
	sum := sha256.Sum256([]byte(k))
	return sum[:]
}

// EncryptTOTPSecret seals a secret for storage.
func EncryptTOTPSecret(secret string) (string, error) {
	gcm, err := totpCipher()
	if err != nil {
		return "", err
	}
	nonce := make([]byte, gcm.NonceSize())
	if _, err := rand.Read(nonce); err != nil {
		return "", err
	}
	sealed := gcm.Seal(nonce, nonce, []byte(secret), nil)
	return base64.StdEncoding.EncodeToString(sealed), nil
}

// DecryptTOTPSecret opens a stored secret.
func DecryptTOTPSecret(stored string) (string, error) {
	raw, err := base64.StdEncoding.DecodeString(stored)
	if err != nil {
		return "", err
	}
	gcm, err := totpCipher()
	if err != nil {
		return "", err
	}
	if len(raw) < gcm.NonceSize() {
		return "", errors.New("stored TOTP secret is too short")
	}
	plain, err := gcm.Open(nil, raw[:gcm.NonceSize()], raw[gcm.NonceSize():], nil)
	if err != nil {
		return "", fmt.Errorf("decrypting TOTP secret (was ADMIN_TOTP_KEY changed?): %w", err)
	}
	return string(plain), nil
}

func totpCipher() (cipher.AEAD, error) {
	block, err := aes.NewCipher(totpKey())
	if err != nil {
		return nil, err
	}
	return cipher.NewGCM(block)
}

// --- recovery codes ---------------------------------------------------------

// NewRecoveryCodes returns n single-use codes like "K7QM-2XRA-PZ4D", for when
// the authenticator is lost. Store only their HashRecoveryCode.
func NewRecoveryCodes(n int) ([]string, error) {
	codes := make([]string, n)
	for i := range codes {
		b := make([]byte, 8)
		if _, err := rand.Read(b); err != nil {
			return nil, err
		}
		s := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(b)[:12]
		codes[i] = s[0:4] + "-" + s[4:8] + "-" + s[8:12]
	}
	return codes, nil
}

// HashRecoveryCode normalises (case, spaces, dashes) and hashes a code.
func HashRecoveryCode(code string) string {
	norm := strings.ToUpper(strings.NewReplacer("-", "", " ", "").Replace(strings.TrimSpace(code)))
	return HashToken(norm)
}

func validateTOTPKey(appEnv string) error {
	if appEnv != "production" {
		return nil
	}
	k := os.Getenv("ADMIN_TOTP_KEY")
	switch {
	case k == "":
		return errors.New("ADMIN_TOTP_KEY must be set in production (it encrypts admins' 2FA secrets)")
	case k == devTOTPKey:
		return errors.New("ADMIN_TOTP_KEY is the development placeholder; set a real key")
	case len(k) < minSecretLength:
		return fmt.Errorf("ADMIN_TOTP_KEY is too short (%d characters); use at least %d", len(k), minSecretLength)
	case k == os.Getenv("ADMIN_JWT_SECRET"):
		return errors.New("ADMIN_TOTP_KEY must differ from ADMIN_JWT_SECRET")
	}
	return nil
}
