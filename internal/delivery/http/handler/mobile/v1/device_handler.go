package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/delivery/http/clientinfo"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

// DeviceHandler turns push notifications on and off for the device a request
// comes from. Which notifications the user wants is a separate, per-user
// setting (/users/notifications) that this never changes.
type DeviceHandler struct {
	repo repository.DeviceRepository
}

func NewDeviceHandler(repo repository.DeviceRepository) *DeviceHandler {
	return &DeviceHandler{repo: repo}
}

// SetPushToken godoc
// @Summary      Receive push notifications on this device
// @Description  Saves the device's push token. The device is the one in the X-Device-ID header and must be signed in.
// @Tags         devices
// @Security     BearerAuth
// @Accept       json
// @Produce      json
// @Param        X-Device-ID  header  string                     true  "The app's id for this install"
// @Param        request      body    dtov1.SetPushTokenRequest  true  "Push token"
// @Success      200  {object}  base.BaseResponse
// @Failure      404  {object}  base.BaseResponse "The device is not signed in"
// @Router       /devices/push-token [put]
func (h *DeviceHandler) SetPushToken(c *gin.Context) {
	var req dtov1.SetPushTokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	h.setPushToken(c, &req.FCMToken)
}

// ClearPushToken godoc
// @Summary      Stop push notifications on this device
// @Description  The device stays signed in; the user's other devices keep their notifications.
// @Tags         devices
// @Security     BearerAuth
// @Produce      json
// @Param        X-Device-ID  header  string  true  "The app's id for this install"
// @Success      200  {object}  base.BaseResponse
// @Failure      404  {object}  base.BaseResponse "The device is not signed in"
// @Router       /devices/push-token [delete]
func (h *DeviceHandler) ClearPushToken(c *gin.Context) {
	h.setPushToken(c, nil)
}

func (h *DeviceHandler) setPushToken(c *gin.Context, token *string) {
	deviceID := clientinfo.From(c).DeviceID
	if deviceID == "" {
		base.Error(c, http.StatusBadRequest, "Device required", "send the "+clientinfo.HeaderDeviceID+" header")
		return
	}
	err := h.repo.SetPushToken(c.Request.Context(), c.MustGet("userID").(uuid.UUID), deviceID, token)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		base.Error(c, http.StatusNotFound, "This device is not signed in", nil)
		return
	}
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to update push notifications", err.Error())
		return
	}
	base.OK(c, nil)
}
