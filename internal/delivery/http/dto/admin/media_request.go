package admindto

type CreateUploadRequest struct {
	Purpose   string `json:"purpose" binding:"required" example:"announcement_image"`
	MimeType  string `json:"mime_type" binding:"required" example:"image/png"`
	SizeBytes int64  `json:"size_bytes" binding:"required"`
}

type CompleteUploadRequest struct {
	Width  *int `json:"width"`
	Height *int `json:"height"`
}
