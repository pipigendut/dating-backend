package entities

import (
	"time"

	"github.com/google/uuid"
)

// EmailCodePurpose is what an emailed code proves.
type EmailCodePurpose string

const (
	// EmailCodeSignUp proves the address before an email sign-up.
	EmailCodeSignUp EmailCodePurpose = "sign_up"
	// EmailCodePasswordReset proves the address to set a new password.
	EmailCodePasswordReset EmailCodePurpose = "password_reset"
)

// EmailCode is a one-time code sent to an address. Only its HMAC is stored.
type EmailCode struct {
	ID         uuid.UUID        `gorm:"type:uuid;primaryKey"`
	CreatedAt  time.Time        `gorm:"not null"`
	Email      string           `gorm:"not null;index:idx_email_codes_email_purpose"`
	Purpose    EmailCodePurpose `gorm:"type:varchar(20);not null;index:idx_email_codes_email_purpose"`
	CodeHash   string           `gorm:"not null"`
	ExpiresAt  time.Time        `gorm:"not null"`
	Attempts   int              `gorm:"not null;default:0"`
	ConsumedAt *time.Time
}
