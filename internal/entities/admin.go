package entities

import (
	"time"

	"github.com/google/uuid"
)

// Role groups permissions for admin accounts. A role with IsSuper holds every
// permission, so it never needs its permission list kept up to date.
type Role struct {
	BaseModel
	Name        string `gorm:"type:varchar(100);uniqueIndex;not null" json:"name"`
	Description string `json:"description"`
	IsSuper     bool   `gorm:"default:false" json:"is_super"`

	Permissions []RolePermission `gorm:"foreignKey:RoleID;constraint:OnDelete:CASCADE" json:"permissions,omitempty"`
}

// RolePermission grants one permission (see internal/rbac) to a role.
type RolePermission struct {
	BaseModel
	RoleID     uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_role_permission" json:"role_id"`
	Permission string    `gorm:"type:varchar(100);not null;uniqueIndex:idx_role_permission" json:"permission"`
}

// Admin is an account of the admin dashboard. Admins are separate from app
// users: they sign in on their own endpoint and get their own tokens.
type Admin struct {
	BaseModel
	Email        string     `gorm:"type:varchar(255);uniqueIndex;not null" json:"email"`
	Name         string     `gorm:"type:varchar(255);not null" json:"name"`
	PasswordHash string     `gorm:"not null" json:"-"`
	RoleID       uuid.UUID  `gorm:"type:uuid;not null;index" json:"role_id"`
	IsActive     bool       `gorm:"default:true" json:"is_active"`
	LastLoginAt  *time.Time `json:"last_login_at,omitempty"`

	// Sign-in throttling: after repeated wrong passwords the account is locked
	// until LockedUntil.
	FailedLoginCount int        `gorm:"default:0" json:"-"`
	LockedUntil      *time.Time `json:"-"`

	// Two-factor authentication (TOTP). TOTPSecret is encrypted; it is set
	// during setup, and TOTPEnabledAt once the admin confirmed a code. These
	// are only written through the dedicated repository methods.
	TOTPSecret    string     `gorm:"column:totp_secret" json:"-"`
	TOTPEnabledAt *time.Time `gorm:"column:totp_enabled_at" json:"-"`
	TOTPLastStep  *int64     `gorm:"column:totp_last_step" json:"-"`

	Role *Role `gorm:"foreignKey:RoleID" json:"role,omitempty"`
}

// HasTwoFactor reports whether the admin finished setting up 2FA.
func (a *Admin) HasTwoFactor() bool { return a.TOTPEnabledAt != nil && a.TOTPSecret != "" }

// AdminRecoveryCode is a single-use code for signing in without the
// authenticator. Only its hash is stored.
type AdminRecoveryCode struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt time.Time
	AdminID   uuid.UUID `gorm:"type:uuid;not null;index"`
	CodeHash  string    `gorm:"not null"`
	UsedAt    *time.Time
}

func (AdminRecoveryCode) TableName() string { return "admin_recovery_codes" }

// AdminSession is a refresh token of an admin. Only its hash is stored.
//
// Tokens rotate on every refresh, so one signed-in browser is a chain of rows
// sharing a FamilyID. RevokedAt is set when a row is used up (rotated) or
// revoked; EndedAt is set on the whole chain when the session is signed out or
// revoked, which also invalidates its access tokens.
type AdminSession struct {
	BaseModel
	AdminID    uuid.UUID  `gorm:"type:uuid;not null;index"`
	FamilyID   uuid.UUID  `gorm:"type:uuid;not null;index"`
	SignedInAt time.Time  `gorm:"not null"`
	TokenHash  string     `gorm:"uniqueIndex;not null"`
	ExpiresAt  time.Time  `gorm:"index"`
	RevokedAt  *time.Time `gorm:"index"`
	EndedAt    *time.Time
	UserAgent  string
	IP         string `gorm:"type:varchar(64)"`
}

// AdminAuditLog records an action an admin took.
type AdminAuditLog struct {
	ID         uuid.UUID      `gorm:"type:uuid;primaryKey" json:"id"`
	CreatedAt  time.Time      `gorm:"autoCreateTime;index" json:"created_at"`
	AdminID    *uuid.UUID     `gorm:"type:uuid;index" json:"admin_id"`
	Action     string         `gorm:"type:varchar(100);index;not null" json:"action"`
	TargetType string         `gorm:"type:varchar(50);index" json:"target_type"`
	TargetID   string         `gorm:"type:varchar(100);index" json:"target_id"`
	Details    map[string]any `gorm:"serializer:json;type:jsonb" json:"details,omitempty"`
	IP         string         `gorm:"type:varchar(64)" json:"ip"`

	Admin *Admin `gorm:"foreignKey:AdminID" json:"admin,omitempty"`
}
