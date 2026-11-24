package admindto

import (
	"time"

	"github.com/google/uuid"
)

type MediaResponse struct {
	ID         uuid.UUID  `json:"id"`
	OwnerID    *uuid.UUID `json:"owner_id,omitempty"`
	Purpose    string     `json:"purpose"`
	Kind       string     `json:"kind"`
	Visibility string     `json:"visibility"`
	MimeType   string     `json:"mime_type"`
	SizeBytes  int64      `json:"size_bytes"`
	Width      *int       `json:"width,omitempty"`
	Height     *int       `json:"height,omitempty"`
	DurationMs *int       `json:"duration_ms,omitempty"`
	URL        string     `json:"url"`
	CreatedAt  time.Time  `json:"created_at"`
}

type UploadTicketResponse struct {
	MediaID   uuid.UUID         `json:"media_id"`
	UploadURL string            `json:"upload_url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}
