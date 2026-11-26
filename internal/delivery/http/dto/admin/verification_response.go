package admindto

import (
	"time"

	"github.com/google/uuid"
)

type VerificationResponse struct {
	ID         uuid.UUID      `json:"id"`
	Mode       string         `json:"mode"`
	Status     string         `json:"status"`
	Score      *float64       `json:"score,omitempty"`
	ReviewNote string         `json:"review_note,omitempty"`
	ReviewedAt *time.Time     `json:"reviewed_at,omitempty"`
	Reviewer   *AdminResponse `json:"reviewer,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	User       *UserListItem  `json:"user,omitempty"`
	Selfie     *MediaResponse `json:"selfie,omitempty"`
	// SelfieDeletedAt is set once an admin deleted the selfie; Selfie is then empty.
	SelfieDeletedAt *time.Time     `json:"selfie_deleted_at,omitempty"`
	SelfieDeletedBy *AdminResponse `json:"selfie_deleted_by,omitempty"`
	// ProfilePhotos are what the reviewer compares the selfie against (detail only).
	ProfilePhotos []PhotoResponse `json:"profile_photos,omitempty"`
}
