package dtov1

import (
	"time"

	"github.com/google/uuid"
)

// CreateMediaUploadRequest asks for a direct-upload URL.
type CreateMediaUploadRequest struct {
	Purpose   string `json:"purpose" binding:"required" example:"profile_photo"`
	MimeType  string `json:"mime_type" binding:"required" example:"image/jpeg"`
	SizeBytes int64  `json:"size_bytes" binding:"required" example:"482113"`
}

// MediaUploadResponse tells the client how to upload the file to storage.
// The client sends the file with Method to UploadURL, including every entry of
// Headers unchanged, then calls the complete endpoint.
type MediaUploadResponse struct {
	MediaID   uuid.UUID         `json:"media_id"`
	UploadURL string            `json:"upload_url"`
	Method    string            `json:"method" example:"PUT"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

// CompleteMediaUploadRequest carries optional metadata measured by the client.
type CompleteMediaUploadRequest struct {
	Width      *int `json:"width"`
	Height     *int `json:"height"`
	DurationMs *int `json:"duration_ms"`
}

type MediaResponse struct {
	ID         uuid.UUID `json:"id"`
	Kind       string    `json:"kind" example:"image"`
	MimeType   string    `json:"mime_type"`
	SizeBytes  int64     `json:"size_bytes"`
	URL        string    `json:"url"`
	Width      *int      `json:"width,omitempty"`
	Height     *int      `json:"height,omitempty"`
	DurationMs *int      `json:"duration_ms,omitempty"`
}
