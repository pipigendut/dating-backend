package v1

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/services"
)

type PresenceHandler struct {
	presence services.PresenceService
}

func NewPresenceHandler(presence services.PresenceService) *PresenceHandler {
	return &PresenceHandler{presence: presence}
}

// GetActiveStatus godoc
// @Summary      Get the "show when I'm active" setting
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=dtov1.ActiveStatusResponse}
// @Router       /users/active-status [get]
func (h *PresenceHandler) GetActiveStatus(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	show, err := h.presence.ShowActive(c.Request.Context(), userID)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get the active status setting", err.Error())
		return
	}
	base.OK(c, dtov1.ActiveStatusResponse{ShowActive: show})
}

// SetActiveStatus godoc
// @Summary      Switch "show when I'm active"
// @Description  When on, the people the user chats with see when they are online or were last active. When off, the user does not see theirs either.
// @Tags         users
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request  body      dtov1.ActiveStatusRequest  true  "Setting"
// @Success      200  {object}  base.BaseResponse{data=dtov1.ActiveStatusResponse}
// @Failure      400  {object}  base.BaseResponse "Invalid request"
// @Router       /users/active-status [put]
func (h *PresenceHandler) SetActiveStatus(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	var req dtov1.ActiveStatusRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request body", err.Error())
		return
	}
	if err := h.presence.SetShowActive(c.Request.Context(), userID, *req.ShowActive); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to update the active status setting", err.Error())
		return
	}
	base.OK(c, dtov1.ActiveStatusResponse{ShowActive: *req.ShowActive})
}
