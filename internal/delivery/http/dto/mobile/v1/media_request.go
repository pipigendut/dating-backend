package dtov1

// CreateMediaUploadRequest asks for a direct-upload URL.
type CreateMediaUploadRequest struct {
	Purpose   string `json:"purpose" binding:"required" example:"profile_photo"`
	MimeType  string `json:"mime_type" binding:"required" example:"image/jpeg"`
	SizeBytes int64  `json:"size_bytes" binding:"required" example:"482113"`
}

// CompleteMediaUploadRequest carries optional metadata measured by the client.
type CompleteMediaUploadRequest struct {
	Width      *int `json:"width"`
	Height     *int `json:"height"`
	DurationMs *int `json:"duration_ms"`
}
