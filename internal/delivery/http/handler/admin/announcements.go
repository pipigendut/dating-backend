package adminhandler

import (
	"github.com/gin-gonic/gin"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/entities"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

func (h *Handler) toAnnouncement(d *adminsvc.AnnouncementDetail) admindto.AnnouncementResponse {
	a := d.Announcement
	resp := admindto.AnnouncementResponse{
		ID: a.ID, Title: a.Title, Body: a.Body, CTALabel: a.CTALabel, CTATarget: a.CTATarget,
		StartsAt: a.StartsAt, EndsAt: a.EndsAt, Frequency: string(a.Frequency), Audience: string(a.Audience),
		Priority: a.Priority, IsActive: a.IsActive, Status: string(d.Status), ViewCount: d.ViewCount,
		CreatedAt: a.CreatedAt, UpdatedAt: a.UpdatedAt,
	}
	if a.Media != nil {
		m := h.toMedia(a.Media)
		resp.Media, resp.ImageURL = &m, &d.ImageURL
	}
	return resp
}

func announcementInput(r admindto.SaveAnnouncementRequest) adminsvc.SaveAnnouncementInput {
	return adminsvc.SaveAnnouncementInput{
		Title: r.Title, Body: r.Body, MediaID: r.MediaID, CTALabel: r.CTALabel, CTATarget: r.CTATarget,
		StartsAt: r.StartsAt, EndsAt: r.EndsAt, Frequency: entities.AnnouncementFrequency(r.Frequency),
		Audience: entities.AnnouncementAudience(r.Audience), Priority: r.Priority, IsActive: r.IsActive,
	}
}

func (h *Handler) announcementResult(c *gin.Context, d *adminsvc.AnnouncementDetail, err error, created bool) {
	if err != nil {
		fail(c, err)
		return
	}
	if created {
		base.Created(c, h.toAnnouncement(d))
		return
	}
	base.OK(c, h.toAnnouncement(d))
}

// ListAnnouncements godoc
// @Summary  Announcements, newest first, with their status and view counts
// @Tags     admin-announcements
// @Security AdminBearer
// @Param    page query int false "Page" default(1)
// @Param    page_size query int false "Page size" default(20)
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.AnnouncementResponse]}
// @Router   /announcements [get]
func (h *Handler) ListAnnouncements(c *gin.Context) {
	p := page(c)
	rows, total, err := h.svc.Announcements.List(c.Request.Context(), p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(rows, h.toAnnouncement), p, total))
}

// GetAnnouncement godoc
// @Summary  One announcement with its status and view count
// @Tags     admin-announcements
// @Security AdminBearer
// @Param    id path string true "Announcement ID"
// @Success  200 {object} base.BaseResponse{data=admindto.AnnouncementResponse}
// @Router   /announcements/{id} [get]
func (h *Handler) GetAnnouncement(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	d, err := h.svc.Announcements.Get(c.Request.Context(), id)
	h.announcementResult(c, d, err, false)
}

// CreateAnnouncement godoc
// @Summary  Create an announcement
// @Tags     admin-announcements
// @Security AdminBearer
// @Param    request body admindto.SaveAnnouncementRequest true "Announcement"
// @Success  201 {object} base.BaseResponse{data=admindto.AnnouncementResponse}
// @Router   /announcements [post]
func (h *Handler) CreateAnnouncement(c *gin.Context) {
	var req admindto.SaveAnnouncementRequest
	if !bind(c, &req) {
		return
	}
	d, err := h.svc.Announcements.Create(c.Request.Context(), actor(c), announcementInput(req))
	h.announcementResult(c, d, err, true)
}

// UpdateAnnouncement godoc
// @Summary  Edit an announcement (a replaced or removed image is deleted)
// @Tags     admin-announcements
// @Security AdminBearer
// @Param    id path string true "Announcement ID"
// @Param    request body admindto.SaveAnnouncementRequest true "Announcement"
// @Success  200 {object} base.BaseResponse{data=admindto.AnnouncementResponse}
// @Router   /announcements/{id} [put]
func (h *Handler) UpdateAnnouncement(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SaveAnnouncementRequest
	if !bind(c, &req) {
		return
	}
	d, err := h.svc.Announcements.Update(c.Request.Context(), actor(c), id, announcementInput(req))
	h.announcementResult(c, d, err, false)
}

// DeleteAnnouncement godoc
// @Summary  Delete an announcement, who saw it, and its uploaded image
// @Tags     admin-announcements
// @Security AdminBearer
// @Param    id path string true "Announcement ID"
// @Success  200 {object} base.BaseResponse
// @Router   /announcements/{id} [delete]
func (h *Handler) DeleteAnnouncement(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Announcements.Delete(c.Request.Context(), actor(c), id); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}
