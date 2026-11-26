package entities

import (
	"time"

	"github.com/google/uuid"
)

// VerificationMode says who decides a face verification request.
type VerificationMode string

const (
	// VerificationModeAuto: the face verification library compares the selfie
	// with the profile photo and decides immediately.
	VerificationModeAuto VerificationMode = "auto"
	// VerificationModeManual: the request waits for an admin to review it.
	VerificationModeManual VerificationMode = "manual"
)

type VerificationStatus string

const (
	VerificationStatusPending  VerificationStatus = "pending"
	VerificationStatusApproved VerificationStatus = "approved"
	VerificationStatusRejected VerificationStatus = "rejected"
)

// VerificationRequest is one attempt by a user to verify their identity with a
// selfie. Requests are kept after they are decided, as the audit trail.
type VerificationRequest struct {
	BaseModel
	UserID uuid.UUID `gorm:"type:uuid;not null;index" json:"user_id"`
	// SelfieMediaID is nil once an admin deleted the selfie (SelfieDeletedAt).
	SelfieMediaID *uuid.UUID         `gorm:"type:uuid" json:"selfie_media_id,omitempty"`
	Mode          VerificationMode   `gorm:"type:varchar(20);not null" json:"mode"`
	Status        VerificationStatus `gorm:"type:varchar(20);not null;index" json:"status"`
	// Score is the similarity reported by the library (automatic mode only).
	Score *float64 `json:"score,omitempty"`

	ReviewedBy *uuid.UUID `gorm:"type:uuid" json:"reviewed_by,omitempty"`
	ReviewedAt *time.Time `json:"reviewed_at,omitempty"`
	// ReviewNote is the reason given to the user when a request is rejected.
	ReviewNote string `json:"review_note,omitempty"`

	// SelfieDeletedAt is when an admin deleted the selfie of a decided request.
	SelfieDeletedAt *time.Time `json:"selfie_deleted_at,omitempty"`
	SelfieDeletedBy *uuid.UUID `gorm:"type:uuid" json:"selfie_deleted_by,omitempty"`

	User          *User  `gorm:"foreignKey:UserID" json:"user,omitempty"`
	SelfieMedia   *Media `gorm:"foreignKey:SelfieMediaID" json:"selfie_media,omitempty"`
	Reviewer      *Admin `gorm:"foreignKey:ReviewedBy" json:"reviewer,omitempty"`
	SelfieDeleter *Admin `gorm:"foreignKey:SelfieDeletedBy" json:"selfie_deleter,omitempty"`
}
