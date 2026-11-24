package admindto

import (
	"time"

	"github.com/google/uuid"
)

// SessionResponse is one signed-in browser of an admin.
type SessionResponse struct {
	ID           uuid.UUID `json:"id"`
	SignedInAt   time.Time `json:"signed_in_at"`
	LastActiveAt time.Time `json:"last_active_at"`
	ExpiresAt    time.Time `json:"expires_at"`
	IP           string    `json:"ip"`
	UserAgent    string    `json:"user_agent"`
	Current      bool      `json:"current"`
}

// RevokeSessionsResponse says how many sessions were signed out.
type RevokeSessionsResponse struct {
	Revoked int64 `json:"revoked"`
}
