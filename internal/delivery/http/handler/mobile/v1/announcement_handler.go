package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/services"
)

type AnnouncementHandler struct {
	announcements *services.AnnouncementService
	media         storageUsecase
}

func NewAnnouncementHandler(announcements *services.AnnouncementService, media storageUsecase) *AnnouncementHandler {
	return &AnnouncementHandler{announcements: announcements, media: media}
}

// ListAnnouncements godoc
// @Summary      Announcements to show now
// @Description  The announcements due for the user: running, for their audience, and not yet seen as often as their frequency allows (once: never seen; daily: not seen in the last 24 hours; every_open: always). Highest priority first, then newest. Report each one shown with POST /announcements/{id}/seen.
// @Tags         announcements
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.AnnouncementResponse}
// @Failure      500  {object}  base.BaseResponse
// @Router       /announcements [get]
func (h *AnnouncementHandler) ListAnnouncements(c *gin.Context) {
	items, err := h.announcements.Due(c.Request.Context(), c.MustGet("userID").(uuid.UUID))
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to retrieve announcements", err.Error())
		return
	}
	out := make([]dtov1.AnnouncementResponse, 0, len(items))
	for _, a := range items {
		item := dtov1.AnnouncementResponse{
			ID: a.ID.String(), Title: a.Title, Body: a.Body, CTALabel: a.CTALabel, CTATarget: a.CTATarget,
		}
		if a.Media != nil {
			url := h.media.MediaURL(a.Media)
			item.ImageURL = &url
		}
		out = append(out, item)
	}
	base.OK(c, out)
}

// MarkAnnouncementSeen godoc
// @Summary      Report an announcement as shown
// @Description  Call it when an announcement is shown; it decides when the announcement is due again. Repeating it is harmless.
// @Tags         announcements
// @Security     BearerAuth
// @Param        id   path  string  true  "Announcement ID"
// @Success      204  "Recorded"
// @Failure      400  {object}  base.BaseResponse
// @Failure      404  {object}  base.BaseResponse
// @Router       /announcements/{id}/seen [post]
func (h *AnnouncementHandler) MarkAnnouncementSeen(c *gin.Context) {
	id, err := uuid.Parse(c.Param("id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid announcement ID", err.Error())
		return
	}
	err = h.announcements.MarkSeen(c.Request.Context(), c.MustGet("userID").(uuid.UUID), id)
	switch {
	case errors.Is(err, services.ErrAnnouncementNotFound):
		base.Error(c, http.StatusNotFound, "Announcement not found", nil)
	case err != nil:
		base.Error(c, http.StatusInternalServerError, "Failed to record the announcement as seen", err.Error())
	default:
		c.Status(http.StatusNoContent)
	}
}
