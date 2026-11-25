package v1

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

type ReportHandler struct {
	reports *services.ReportService
}

func NewReportHandler(reports *services.ReportService) *ReportHandler {
	return &ReportHandler{reports: reports}
}

// Report godoc
// @Summary      Report a user or a group to the moderators
// @Description  Reasons: fake_profile, inappropriate_content, harassment, scam, underage, other ("other" needs details). From a chat, pass conversation_id: its last messages are kept as evidence. Without it, the most recent chat with them is used if there is one, including a chat ended by an unmatch in the last 30 days. also_block blocks them too. Reporting again while a report is still open files nothing new.
// @Tags         reports
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.ReportRequest true "The report"
// @Success      200  {object}  base.BaseResponse
// @Failure      400  {object}  base.BaseResponse "Invalid report, yourself, or a chat you are not in"
// @Failure      404  {object}  base.BaseResponse "No such user or group"
// @Router       /reports [post]
func (h *ReportHandler) Report(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	var req dtov1.ReportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	err := h.reports.Report(c.Request.Context(), userID, services.ReportInput{
		EntityID:       req.EntityID,
		Reason:         entities.ReportReason(req.Reason),
		Details:        req.Details,
		ConversationID: req.ConversationID,
		AlsoBlock:      req.AlsoBlock,
	})
	switch {
	case err == nil:
		base.OK(c, nil)
	case errors.Is(err, services.ErrEntityNotFound):
		base.Error(c, http.StatusNotFound, err.Error(), nil)
	case errors.Is(err, services.ErrInvalidReport), errors.Is(err, services.ErrCannotReportSelf),
		errors.Is(err, services.ErrReportNotInChat):
		base.Error(c, http.StatusBadRequest, err.Error(), nil)
	default:
		_ = c.Error(err)
		base.Error(c, http.StatusInternalServerError, "Internal server error", nil)
	}
}
