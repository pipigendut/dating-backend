package v1

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
)

type EventHandler struct {
	events  *services.EventService
	storage storageUsecase
	users   userGetter
}

func NewEventHandler(events *services.EventService, storage storageUsecase, users userGetter) *EventHandler {
	return &EventHandler{events: events, storage: storage, users: users}
}

func eventError(c *gin.Context, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, services.ErrEventNotFound), errors.Is(err, services.ErrParticipantNotFound),
		errors.Is(err, services.ErrInviteeNotFound), errors.Is(err, services.ErrCommentNotFound):
		status = http.StatusNotFound
	case errors.Is(err, services.ErrNotEventOrganizer), errors.Is(err, services.ErrNotEventParticipant):
		status = http.StatusForbidden
	case errors.Is(err, services.ErrEventNotOngoing), errors.Is(err, services.ErrResultsNotReady):
		status = http.StatusConflict
	case errors.Is(err, services.ErrInvalidComment), errors.Is(err, services.ErrInvalidReport):
		status = http.StatusBadRequest
	case errors.Is(err, services.ErrEventFull), errors.Is(err, services.ErrAlreadyParticipant),
		errors.Is(err, services.ErrAlreadyInvited), errors.Is(err, services.ErrEventStatus),
		errors.Is(err, services.ErrEventNotJoinable), errors.Is(err, services.ErrInviteUnusable):
		status = http.StatusConflict
	case errors.Is(err, services.ErrOrganizerNotInvited), errors.Is(err, services.ErrInvalidQuota):
		status = http.StatusBadRequest
	}
	if status == http.StatusInternalServerError {
		_ = c.Error(err)
		base.Error(c, status, "Internal server error", nil)
		return
	}
	base.Error(c, status, err.Error(), nil)
}

func (h *EventHandler) summary(e *entities.Event) dtov1.EventSummary {
	out := dtov1.EventSummary{
		ID: e.ID, Title: e.Title, Location: e.Location, StartsAt: e.StartsAt, EndsAt: e.EndsAt,
		Status: string(e.Status), PrimaryColor: e.PrimaryColor, SecondaryColor: e.SecondaryColor,
	}
	if e.Cover != nil {
		out.CoverURL = h.storage.MediaURL(e.Cover)
	}
	return out
}

func person(u *entities.User) *dtov1.EventPersonDTO {
	if u == nil {
		return nil
	}
	return &dtov1.EventPersonDTO{UserID: u.ID, Name: u.FullName}
}

func pathUUID(c *gin.Context, name string) (uuid.UUID, bool) {
	id, err := uuid.Parse(c.Param(name))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid "+name, nil)
		return uuid.Nil, false
	}
	return id, true
}

func pageOf(c *gin.Context) repository.Page {
	n, _ := strconv.Atoi(c.DefaultQuery("page", "1"))
	size, _ := strconv.Atoi(c.DefaultQuery("page_size", "30"))
	return repository.Page{Number: n, Size: size}.Normalize()
}

// MyEvents godoc
// @Summary  Your events: invitations, events you take part in, events you organize
// @Tags     events
// @Security BearerAuth
// @Success  200 {object} base.BaseResponse{data=dtov1.MyEventsResponse}
// @Router   /events [get]
func (h *EventHandler) MyEvents(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	mine, err := h.events.MyEvents(c.Request.Context(), userID)
	if err != nil {
		eventError(c, err)
		return
	}
	out := dtov1.MyEventsResponse{
		Invitations:   make([]dtov1.EventInvitationDTO, 0, len(mine.Invitations)),
		Participating: make([]dtov1.EventSummary, 0, len(mine.Participating)),
		Organizing:    make([]dtov1.EventSummary, 0, len(mine.Organizing)),
	}
	for i := range mine.Invitations {
		inv := &mine.Invitations[i]
		if inv.Event != nil {
			out.Invitations = append(out.Invitations, dtov1.EventInvitationDTO{InviteID: inv.ID, ExpiresAt: inv.ExpiresAt, Event: h.summary(inv.Event)})
		}
	}
	for i := range mine.Participating {
		out.Participating = append(out.Participating, h.summary(&mine.Participating[i]))
	}
	for i := range mine.Organizing {
		out.Organizing = append(out.Organizing, h.summary(&mine.Organizing[i]))
	}
	base.OK(c, out)
}

// GetEvent godoc
// @Summary  One event, for its organizers, participants and invitees
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventResponse}
// @Failure  404 {object} base.BaseResponse
// @Router   /events/{id} [get]
func (h *EventHandler) GetEvent(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	view, err := h.events.Get(c.Request.Context(), userID, id)
	if err != nil {
		eventError(c, err)
		return
	}
	e := view.Event
	out := dtov1.EventResponse{
		EventSummary: h.summary(e), Description: e.Description, Quota: e.Quota, MaxQuota: e.MaxQuota,
		ParticipantCount: view.ParticipantCount, MyRole: string(view.Role), InviteID: view.InviteID,
		Organizers: make([]dtov1.EventPersonDTO, 0, len(e.Organizers)),
	}
	for _, o := range e.Organizers {
		if p := person(o.User); p != nil {
			out.Organizers = append(out.Organizers, *p)
		}
	}
	base.OK(c, out)
}

// ListParticipants godoc
// @Summary  Who takes part (organizers are not listed)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    page query int false "Page"
// @Param    page_size query int false "Page size"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventParticipantPage}
// @Router   /events/{id}/participants [get]
func (h *EventHandler) ListParticipants(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	page := pageOf(c)
	list, err := h.events.Participants(c.Request.Context(), userID, id, page)
	if err != nil {
		eventError(c, err)
		return
	}
	rows, total := list.Rows, list.Total
	items := make([]dtov1.EventParticipantResponse, 0, len(rows))
	for _, r := range rows {
		item := dtov1.EventParticipantResponse{
			EntityID: r.EntityID, Type: r.EntityType, UserID: r.UserID, Name: r.Name, Age: entities.AgeOf(r.DateOfBirth, time.Now()),
			IsVerified: r.VerifiedAt != nil, JoinedAt: r.JoinedAt, LikedByMe: list.LikedByMe[r.EntityID],
		}
		if r.Photo != nil {
			item.PhotoURL = h.storage.MediaURL(r.Photo)
		}
		items = append(items, item)
	}
	base.OK(c, dtov1.EventParticipantPage{Items: items, Page: page.Number, PageSize: page.Size, Total: total})
}

// InviteByUsername godoc
// @Summary  Invite an account by its username (organizers); emails stay private
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    request body dtov1.InviteByUsernameRequest true "Username"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventInviteResponse}
// @Failure  404 {object} base.BaseResponse "No account with that username"
// @Failure  409 {object} base.BaseResponse "Full, already invited or taking part"
// @Router   /events/{id}/invites [post]
func (h *EventHandler) InviteByUsername(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	var req dtov1.InviteByUsernameRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	invite, err := h.events.InviteByUsername(c.Request.Context(), userID, id, req.Username)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, inviteResponse(invite, time.Now()))
}

func inviteResponse(i *entities.EventInvite, now time.Time) dtov1.EventInviteResponse {
	return dtov1.EventInviteResponse{
		ID: i.ID, Kind: string(i.Kind), Status: string(i.Status),
		Expired:   i.Status == entities.EventInvitePending && !now.Before(i.ExpiresAt),
		CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, Invitee: person(i.Invitee), UsedBy: person(i.UsedBy),
	}
}

// CreateInviteLink godoc
// @Summary  Make a single-use invite link (organizers); the URL is shown once
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventInviteLinkResponse}
// @Router   /events/{id}/invite-links [post]
func (h *EventHandler) CreateInviteLink(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	link, err := h.events.CreateInviteLink(c.Request.Context(), userID, id)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.EventInviteLinkResponse{InviteID: link.Invite.ID, URL: link.URL, Token: link.Token, ExpiresAt: link.Invite.ExpiresAt})
}

// ListInvites godoc
// @Summary  The event's invites and links (organizers)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventInvitePage}
// @Router   /events/{id}/invites [get]
func (h *EventHandler) ListInvites(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	page := pageOf(c)
	invites, total, err := h.events.Invites(c.Request.Context(), userID, id, page)
	if err != nil {
		eventError(c, err)
		return
	}
	now := time.Now()
	items := make([]dtov1.EventInviteResponse, 0, len(invites))
	for i := range invites {
		items = append(items, inviteResponse(&invites[i], now))
	}
	base.OK(c, dtov1.EventInvitePage{Items: items, Page: page.Number, PageSize: page.Size, Total: total})
}

// RevokeInvite godoc
// @Summary  Withdraw a pending invite or link (organizers)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    invite_id path string true "Invite ID"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/invites/{invite_id} [delete]
func (h *EventHandler) RevokeInvite(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	inviteID, ok := pathUUID(c, "invite_id")
	if !ok {
		return
	}
	if err := h.events.RevokeInvite(c.Request.Context(), userID, id, inviteID); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

// SetQuota godoc
// @Summary  Change the quota, up to the maximum the admin set (organizers)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    request body dtov1.SetQuotaRequest true "Quota"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/quota [patch]
func (h *EventHandler) SetQuota(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	var req dtov1.SetQuotaRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	if err := h.events.SetQuota(c.Request.Context(), userID, id, req.Quota); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

// RemoveParticipant godoc
// @Summary  Take a participant out of the event (organizers)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    entity_id path string true "Participant's entity ID"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/participants/{entity_id} [delete]
func (h *EventHandler) RemoveParticipant(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	entityID, ok := pathUUID(c, "entity_id")
	if !ok {
		return
	}
	if err := h.events.RemoveParticipant(c.Request.Context(), userID, id, entityID); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

// StartEvent godoc
// @Summary  Start a published event (organizers)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/start [post]
func (h *EventHandler) StartEvent(c *gin.Context) { h.status(c, h.events.Start) }

// EndEvent godoc
// @Summary  End a running event (organizers); it becomes read-only
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/end [post]
func (h *EventHandler) EndEvent(c *gin.Context) { h.status(c, h.events.End) }

func (h *EventHandler) status(c *gin.Context, move func(ctx context.Context, organizerID, eventID uuid.UUID) error) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	if err := move(c.Request.Context(), userID, id); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

// AcceptInvite godoc
// @Summary  Accept a direct invite to an event
// @Tags     events
// @Security BearerAuth
// @Param    invite_id path string true "Invite ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventJoinedResponse}
// @Failure  409 {object} base.BaseResponse "No longer valid, full, or already taking part"
// @Router   /event-invites/{invite_id}/accept [post]
func (h *EventHandler) AcceptInvite(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	inviteID, ok := pathUUID(c, "invite_id")
	if !ok {
		return
	}
	eventID, err := h.events.AcceptInvite(c.Request.Context(), userID, inviteID)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.EventJoinedResponse{EventID: eventID})
}

// DeclineInvite godoc
// @Summary  Decline a direct invite to an event
// @Tags     events
// @Security BearerAuth
// @Param    invite_id path string true "Invite ID"
// @Success  200 {object} base.BaseResponse
// @Router   /event-invites/{invite_id}/decline [post]
func (h *EventHandler) DeclineInvite(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	inviteID, ok := pathUUID(c, "invite_id")
	if !ok {
		return
	}
	if err := h.events.DeclineInvite(c.Request.Context(), userID, inviteID); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

// PreviewInviteLink godoc
// @Summary  The event an invite link leads to, without using the link
// @Tags     events
// @Security BearerAuth
// @Param    token path string true "Link token"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventLinkPreviewResponse}
// @Router   /event-invites/links/{token} [get]
func (h *EventHandler) PreviewInviteLink(c *gin.Context) {
	preview, err := h.events.PreviewLink(c.Request.Context(), c.Param("token"))
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.EventLinkPreviewResponse{Event: h.summary(preview.Event), Usable: preview.Usable})
}

// AcceptInviteLink godoc
// @Summary  Join an event with an invite link (single use)
// @Tags     events
// @Security BearerAuth
// @Param    token path string true "Link token"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventJoinedResponse}
// @Failure  409 {object} base.BaseResponse "Already used, expired, revoked, or the event is full"
// @Router   /event-invites/links/{token}/accept [post]
func (h *EventHandler) AcceptInviteLink(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	eventID, err := h.events.AcceptLink(c.Request.Context(), userID, c.Param("token"))
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.EventJoinedResponse{EventID: eventID})
}
