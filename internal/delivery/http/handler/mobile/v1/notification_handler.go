package v1

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/services"
)

type NotificationHandler struct {
	notifConfigService services.NotificationConfigService
}

func NewNotificationHandler(notifConfigService services.NotificationConfigService) *NotificationHandler {
	return &NotificationHandler{
		notifConfigService: notifConfigService,
	}
}

// GetUserSettings godoc
// @Summary      Get user notification settings
// @Description  Fetches the list of all master notification settings with the current user's preferences.
// @Tags         notifications
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.NotificationSettingResponse} "List of notification settings"
// @Failure      401  {object}  base.BaseResponse "Unauthorized"
// @Failure      500  {object}  base.BaseResponse "Internal server error"
// @Router       /users/notifications [get]
func (h *NotificationHandler) GetUserSettings(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	settings, err := h.notifConfigService.GetUserSettings(c.Request.Context(), userID)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to fetch notification settings", err.Error())
		return
	}

	var res []dtov1.NotificationSettingResponse
	for _, s := range settings {
		res = append(res, dtov1.NotificationSettingResponse{
			ID:           s.NotificationSettingID,
			Type:         s.NotificationSetting.Type,
			Title:        s.NotificationSetting.Title,
			Description:  s.NotificationSetting.Description,
			IsEnable:     s.NotificationSetting.IsEnable,
			IsUserEnable: s.IsEnable,
		})
	}

	base.OK(c, res)
}

// UpdateUserSetting godoc
// @Summary      Update a user notification setting
// @Description  Enables or disables a specific notification type for the authenticated user using upsert logic.
// @Tags         notifications
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request     body      dtov1.NotificationSettingRequest true "Update payload"
// @Success      200  {object}  base.BaseResponse "Success"
// @Failure      400  {object}  base.BaseResponse "Invalid request"
// @Failure      401  {object}  base.BaseResponse "Unauthorized"
// @Failure      500  {object}  base.BaseResponse "Internal server error"
// @Router       /users/notifications [post]
func (h *NotificationHandler) UpdateUserSetting(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	var req dtov1.NotificationSettingRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request body", err.Error())
		return
	}

	if err := h.notifConfigService.UpdateUserSetting(c.Request.Context(), userID, req.NotificationSettingID, req.IsEnable); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to update notification setting", err.Error())
		return
	}

	base.OK(c, nil)
}
