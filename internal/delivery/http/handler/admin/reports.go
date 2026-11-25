package adminhandler

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

func toReport(r *repository.ReportItem) admindto.ReportResponse {
	out := admindto.ReportResponse{
		ID: r.ID, CreatedAt: r.CreatedAt, Status: string(r.Status), Reason: string(r.Reason), Details: r.Details,
		Reporter:      admindto.ReportPerson{UserID: r.ReporterUserID, Name: r.ReporterName},
		ReporterTotal: r.ReporterTotal,
		Target: admindto.ReportTarget{
			EntityID: r.ReportedEntityID, Type: r.TargetType, UserID: r.TargetUserID, Name: r.TargetName,
			Deleted: r.TargetDeleted,
		},
		OpenOnTarget:   r.OpenOnTarget,
		FromChat:       r.EventCommentID == nil && (r.ConversationID != nil || len(r.Evidence) > 0),
		FromComment:    r.EventCommentID != nil,
		ResolvedAt:     r.ResolvedAt,
		ResolvedBy:     r.ResolvedByName,
		ResolutionNote: r.ResolutionNote,
	}
	if r.ActionUserID != nil {
		out.ActionUser = &admindto.ReportPerson{UserID: *r.ActionUserID, Name: r.ActionUserName}
	}
	if r.EventID != nil {
		out.Event = &admindto.ReportEvent{ID: *r.EventID, Title: r.EventTitle}
	}
	return out
}

// ListReports godoc
// @Summary  Reports users filed, newest first
// @Tags     admin-reports
// @Security AdminBearer
// @Param    status   query string false "open, dismissed or actioned"
// @Param    user_id  query string false "Only reports about this user (on them or a group they are in)"
// @Param    page     query int    false "Page"
// @Param    page_size query int   false "Page size"
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.ReportResponse]}
// @Router   /reports [get]
func (h *Handler) ListReports(c *gin.Context) {
	p := page(c)
	f := repository.ReportFilter{Status: entities.ReportStatus(c.Query("status")), Page: p}
	if id, err := uuid.Parse(c.Query("user_id")); err == nil {
		f.UserID = &id
	}
	items, total, err := h.svc.Reports.List(c.Request.Context(), f)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(items, toReport), p, total))
}

// GetReport godoc
// @Summary  One report with its chat evidence and the people it is about
// @Tags     admin-reports
// @Security AdminBearer
// @Param    id path string true "Report ID"
// @Success  200 {object} base.BaseResponse{data=admindto.ReportDetailResponse}
// @Router   /reports/{id} [get]
func (h *Handler) GetReport(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	d, err := h.svc.Reports.Get(c.Request.Context(), id)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toReportDetail(d))
}

func (h *Handler) toReportDetail(d *adminsvc.ReportDetail) admindto.ReportDetailResponse {
	out := admindto.ReportDetailResponse{
		ReportResponse: toReport(&d.ReportItem),
		Evidence:       make([]admindto.ReportMessage, 0, len(d.Evidence)),
		Members:        mapEach(d.Members, h.toUserItem),
	}
	for _, m := range d.Evidence {
		out.Evidence = append(out.Evidence, admindto.ReportMessage{
			SenderID: m.SenderID, SenderName: m.SenderName, FromReporter: m.SenderID == d.ReporterUserID,
			Type: m.Type, Content: m.Content, SentAt: m.SentAt,
		})
	}
	return out
}

// DismissReport godoc
// @Summary  Close a report without action
// @Tags     admin-reports
// @Security AdminBearer
// @Param    id path string true "Report ID"
// @Param    request body admindto.DismissReportRequest false "Note"
// @Success  200 {object} base.BaseResponse{data=admindto.ReportDetailResponse}
// @Failure  409 {object} base.BaseResponse "Already resolved"
// @Router   /reports/{id}/dismiss [post]
func (h *Handler) DismissReport(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.DismissReportRequest
	if c.Request.ContentLength != 0 && !bind(c, &req) {
		return
	}
	if err := h.svc.Reports.Dismiss(c.Request.Context(), actor(c), id, req.Note); err != nil {
		fail(c, err)
		return
	}
	h.GetReport(c)
}

// ActOnReport godoc
// @Summary  Ban the reported user (or a member of the reported group) and close every open report on them
// @Description Also needs the users.manage permission.
// @Tags     admin-reports
// @Security AdminBearer
// @Param    id path string true "Report ID"
// @Param    request body admindto.ActOnReportRequest true "Whom to ban and why"
// @Success  200 {object} base.BaseResponse{data=admindto.ReportActionResponse}
// @Failure  403 {object} base.BaseResponse "Missing users.manage"
// @Failure  409 {object} base.BaseResponse "Already resolved"
// @Router   /reports/{id}/action [post]
func (h *Handler) ActOnReport(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.ActOnReportRequest
	if !bind(c, &req) {
		return
	}
	closed, err := h.svc.Reports.Act(c.Request.Context(), actor(c), id, adminsvc.ActInput{
		UserID: req.UserID, BanReason: req.BanReason, Note: req.Note,
	})
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.ReportActionResponse{ReportsClosed: closed})
}
