package v1

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

type mediaUsecase interface {
	CreateUpload(ctx context.Context, ownerID *uuid.UUID, in services.CreateUploadInput) (*services.UploadTicket, error)
	CompleteUpload(ctx context.Context, ownerID *uuid.UUID, mediaID uuid.UUID, meta services.MediaMeta) (*entities.Media, error)
	MediaURL(media *entities.Media) string
}

// MediaHandler exposes the single upload flow shared by every feature:
// request an upload URL, upload straight to storage, then confirm.
type MediaHandler struct {
	media mediaUsecase
}

func NewMediaHandler(media mediaUsecase) *MediaHandler {
	return &MediaHandler{media: media}
}

// CreateUpload godoc
// @Summary      Request a media upload URL
// @Description  Validates the file against the purpose's policy and returns a signed URL for a direct upload.
// @Tags         media
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.CreateMediaUploadRequest true "Upload request"
// @Success      200  {object}  base.BaseResponse{data=dtov1.MediaUploadResponse} "Upload ticket"
// @Router       /media/uploads [post]
func (h *MediaHandler) CreateUpload(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	h.createUpload(c, &userID)
}

// CreateUploadPublic godoc
// @Summary      Request a media upload URL before registering
// @Description  Same as /media/uploads for clients that are not logged in yet. Only purposes that allow anonymous uploads (registration photos) are accepted.
// @Tags         media
// @Accept       json
// @Produce      json
// @Param        request body dtov1.CreateMediaUploadRequest true "Upload request"
// @Success      200  {object}  base.BaseResponse{data=dtov1.MediaUploadResponse} "Upload ticket"
// @Router       /media/public-uploads [post]
func (h *MediaHandler) CreateUploadPublic(c *gin.Context) {
	h.createUpload(c, nil)
}

// CompleteUpload godoc
// @Summary      Confirm a media upload
// @Description  Verifies the uploaded file in storage and marks the media ready to be attached.
// @Tags         media
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id      path string true "Media ID"
// @Param        request body dtov1.CompleteMediaUploadRequest false "Optional metadata"
// @Success      200  {object}  base.BaseResponse{data=dtov1.MediaResponse} "Media"
// @Router       /media/uploads/{id}/complete [post]
func (h *MediaHandler) CompleteUpload(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	h.completeUpload(c, &userID)
}

// CompleteUploadPublic godoc
// @Summary      Confirm a media upload made before registering
// @Tags         media
// @Accept       json
// @Produce      json
// @Param        id      path string true "Media ID"
// @Param        request body dtov1.CompleteMediaUploadRequest false "Optional metadata"
// @Success      200  {object}  base.BaseResponse{data=dtov1.MediaResponse} "Media"
// @Router       /media/public-uploads/{id}/complete [post]
func (h *MediaHandler) CompleteUploadPublic(c *gin.Context) {
	h.completeUpload(c, nil)
}

func (h *MediaHandler) createUpload(c *gin.Context, ownerID *uuid.UUID) {
	var req dtov1.CreateMediaUploadRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}

	ticket, err := h.media.CreateUpload(c.Request.Context(), ownerID, services.CreateUploadInput{
		Purpose:   entities.MediaPurpose(req.Purpose),
		MimeType:  req.MimeType,
		SizeBytes: req.SizeBytes,
	})
	if err != nil {
		base.Error(c, mediaErrorStatus(err), "Failed to create upload", err.Error())
		return
	}

	base.OK(c, dtov1.MediaUploadResponse{
		MediaID:   ticket.Media.ID,
		UploadURL: ticket.UploadURL,
		Method:    ticket.Method,
		Headers:   ticket.Headers,
		ExpiresAt: ticket.ExpiresAt,
	})
}

func (h *MediaHandler) completeUpload(c *gin.Context, ownerID *uuid.UUID) {
	mediaID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid media ID", err.Error())
		return
	}

	// The body is optional: metadata is a nicety, not a requirement.
	var req dtov1.CompleteMediaUploadRequest
	if c.Request.ContentLength != 0 {
		if err := c.ShouldBindJSON(&req); err != nil {
			base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
			return
		}
	}

	media, err := h.media.CompleteUpload(c.Request.Context(), ownerID, mediaID, services.MediaMeta{
		Width:      req.Width,
		Height:     req.Height,
		DurationMs: req.DurationMs,
	})
	if err != nil {
		base.Error(c, mediaErrorStatus(err), "Failed to complete upload", err.Error())
		return
	}

	base.OK(c, dtov1.MediaResponse{
		ID:         media.ID,
		Kind:       string(media.Kind),
		MimeType:   media.MimeType,
		SizeBytes:  media.SizeBytes,
		URL:        h.media.MediaURL(media),
		Width:      media.Width,
		Height:     media.Height,
		DurationMs: media.DurationMs,
	})
}

// mediaErrorStatus maps a media service error to an HTTP status.
func mediaErrorStatus(err error) int {
	switch {
	case errors.Is(err, services.ErrMediaNotFound):
		return http.StatusNotFound
	case errors.Is(err, services.ErrMediaForbidden):
		return http.StatusForbidden
	case errors.Is(err, services.ErrMediaTooLarge):
		return http.StatusRequestEntityTooLarge
	case errors.Is(err, services.ErrUnsupportedMediaType):
		return http.StatusUnsupportedMediaType
	case errors.Is(err, services.ErrUploadIncomplete), errors.Is(err, services.ErrMediaNotReady):
		return http.StatusConflict
	case errors.Is(err, services.ErrUnknownMediaPurpose), errors.Is(err, services.ErrInvalidMedia):
		return http.StatusBadRequest
	case errors.Is(err, services.ErrStorageNotConfigured):
		return http.StatusServiceUnavailable
	}
	return http.StatusInternalServerError
}
