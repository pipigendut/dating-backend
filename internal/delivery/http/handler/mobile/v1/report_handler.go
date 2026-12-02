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
	storage storageUsecase
}

func NewReportHandler(reports *services.ReportService, storage storageUsecase) *ReportHandler {
	return &ReportHandler{reports: reports, storage: storage}
}

// RecentEndedChats godoc
// @Summary      People you chatted with in chats that ended in the last 30 days
// @Description  After an unmatch, or when the other person deleted their account, the chat disappears from the app. Its messages are kept for 30 days, and these people can still be reported from here (the report carries the chat).
// @Tags         reports
// @Produce      json
// @Security     BearerAuth
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.EndedChatResponse}
// @Router       /reports/recent-chats [get]
func (h *ReportHandler) RecentEndedChats(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	partners, err := h.reports.RecentEndedChats(c.Request.Context(), userID)
	if err != nil {
		_ = c.Error(err)
		base.Error(c, http.StatusInternalServerError, "Internal server error", nil)
		return
	}
	out := make([]dtov1.EndedChatResponse, 0, len(partners))
	for _, p := range partners {
		item := dtov1.EndedChatResponse{
			EntityID: p.EntityID, Type: p.EntityType, Name: p.Name,
			AccountDeleted: p.AccountDeleted, EndedAt: p.EndedAt, Reported: p.Reported,
		}
		if p.Photo != nil {
			item.PhotoURL = h.storage.MediaURL(p.Photo)
		}
		out = append(out, item)
	}
	base.OK(c, out)
}

// Report godoc
// @Summary      Report a user or a group to the moderators
// @Description  Reasons: fake_profile, inappropriate_content, harassment, scam, underage, other ("other" needs details). From a chat, pass conversation_id: its last messages are kept as evidence. Without it, the most recent chat with them is used if there is one, including a chat ended by an unmatch in the last 30 days. also_block blocks them too. Reporting them again while your report is still open files nothing new and answers 409 already_reported (also_block is still applied).
// @Tags         reports
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        request body dtov1.ReportRequest true "The report"
// @Success      200  {object}  base.BaseResponse
// @Failure      400  {object}  base.BaseResponse "Invalid report, yourself, or a chat you are not in"
// @Failure      404  {object}  base.BaseResponse "No such user or group"
// @Failure      409  {object}  base.BaseResponse "already_reported: your report on them is still open"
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
		EventID:        req.EventID,
	})
	switch {
	case err == nil:
		base.OK(c, nil)
	case errors.Is(err, services.ErrAlreadyReported):
		base.Error(c, http.StatusConflict, err.Error(), gin.H{"code": "already_reported"})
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
