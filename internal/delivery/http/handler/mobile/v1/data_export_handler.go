package v1

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	"github.com/pipigendut/dating-backend/internal/services"
	"gorm.io/gorm"
)

type DataExportHandler struct {
	exports *services.DataExportService
}

func NewDataExportHandler(exports *services.DataExportService) *DataExportHandler {
	return &DataExportHandler{exports: exports}
}

// Export godoc
// @Summary      Download my data
// @Description  Everything Swipee holds about the signed-in user, as a JSON file (swipee-data-<date>.json): account, sign-in methods, devices, notification settings, profile (with coordinates and verification requests), photos, swipes, matches, unmatches, blocks, reports filed, chats, groups, events and purchases. Other people appear by display name and entity id only. In chats only the user's own messages are included in full; the others' are counted. Photo, selfie and attachment links are short-lived. Limited to a few downloads a day.
// @Tags         users
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  services.DataExport "The file, sent as an attachment (not in the envelope)"
// @Failure      404  {object}  base.BaseResponse "User not found"
// @Failure      429  {object}  base.BaseResponse "Too many downloads today"
// @Router       /users/me/export [get]
func (h *DataExportHandler) Export(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	export, err := h.exports.Export(c.Request.Context(), userID)
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			base.Error(c, http.StatusNotFound, "User not found", nil)
			return
		}
		usersLogger.ErrorContext(c.Request.Context(), "data export failed", "error", err)
		base.Error(c, http.StatusInternalServerError, "Could not prepare your data", nil)
		return
	}
	body, err := json.MarshalIndent(export, "", "  ")
	if err != nil {
		usersLogger.ErrorContext(c.Request.Context(), "data export not encoded", "error", err)
		base.Error(c, http.StatusInternalServerError, "Could not prepare your data", nil)
		return
	}
	c.Header("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, dataExportFileName(export.GeneratedAt)))
	c.Header("Cache-Control", "no-store")
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}

// dataExportFileName is the export's file name for the day it was made.
func dataExportFileName(at time.Time) string {
	return "swipee-data-" + at.UTC().Format(time.DateOnly) + ".json"
}
