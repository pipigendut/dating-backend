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
	var cooldown *services.RequestCooldownError
	if errors.As(err, &cooldown) {
		base.Error(c, http.StatusConflict, err.Error(), gin.H{"code": "request_cooldown", "retry_at": cooldown.RetryAt})
		return
	}
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, services.ErrEventNotFound), errors.Is(err, services.ErrParticipantNotFound),
		errors.Is(err, services.ErrInviteeNotFound), errors.Is(err, services.ErrCommentNotFound),
		errors.Is(err, services.ErrRequestNotFound), errors.Is(err, services.ErrShareLinkUnusable):
		status = http.StatusNotFound
	case errors.Is(err, services.ErrNotEventOrganizer), errors.Is(err, services.ErrNotEventParticipant):
		status = http.StatusForbidden
	case errors.Is(err, services.ErrEventNotOngoing), errors.Is(err, services.ErrResultsNotReady):
		status = http.StatusConflict
	case errors.Is(err, services.ErrInvalidComment), errors.Is(err, services.ErrInvalidReport):
		status = http.StatusBadRequest
	case errors.Is(err, services.ErrEventFull), errors.Is(err, services.ErrAlreadyParticipant),
		errors.Is(err, services.ErrAlreadyInvited), errors.Is(err, services.ErrEventStatus),
		errors.Is(err, services.ErrEventNotJoinable), errors.Is(err, services.ErrInviteUnusable),
		errors.Is(err, services.ErrAlreadyRequested), errors.Is(err, services.ErrInvitedToEvent):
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
		Status: string(e.Status), Visibility: string(e.Visibility), PrimaryColor: e.PrimaryColor, SecondaryColor: e.SecondaryColor,
	}
	if e.Cover != nil {
		out.CoverURL = h.storage.MediaURL(e.Cover)
	}
	return out
}

func requestState(st *services.JoinRequestState) *dtov1.JoinRequestStateDTO {
	if st == nil {
		return nil
	}
	return &dtov1.JoinRequestStateDTO{Status: string(st.Status), RetryAt: st.RetryAt}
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
// @Summary  Event mode: your invitations, events you take part in or organize, and public events to request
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
		Public:        make([]dtov1.PublicEventDTO, 0, len(mine.Public)),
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
	for i := range mine.Public {
		e := &mine.Public[i]
		item := dtov1.PublicEventDTO{Event: h.summary(e)}
		if st, ok := mine.Requests[e.ID]; ok {
			item.MyRequest = requestState(&st)
		}
		out.Public = append(out.Public, item)
	}
	base.OK(c, out)
}

// GetEvent godoc
// @Summary  One event, for its organizers, participants and invitees, and for anyone if it is public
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
	base.OK(c, h.eventResponse(view))
}

func (h *EventHandler) eventResponse(view *services.EventView) dtov1.EventResponse {
	e := view.Event
	out := dtov1.EventResponse{
		EventSummary: h.summary(e), Description: e.Description, Quota: e.Quota, MaxQuota: e.MaxQuota,
		ParticipantCount: view.ParticipantCount, MyRole: string(view.Role), InviteID: view.InviteID,
		MyRequest: requestState(view.Request), PendingRequests: view.PendingRequests,
		Organizers: make([]dtov1.EventPersonDTO, 0, len(e.Organizers)),
	}
	for _, o := range e.Organizers {
		if p := person(o.User); p != nil {
			out.Organizers = append(out.Organizers, *p)
		}
	}
	return out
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
		ID: i.ID, Status: string(i.Status),
		Expired:   i.Status == entities.EventInvitePending && !now.Before(i.ExpiresAt),
		CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, Invitee: person(i.Invitee),
	}
}

// GetShareLink godoc
// @Summary  The event's share link (organizers); made on first use
// @Description  Whoever opens the link can request to join; organizers approve them.
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventShareLinkResponse}
// @Router   /events/{id}/share-link [get]
func (h *EventHandler) GetShareLink(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	url, err := h.events.ShareLink(c.Request.Context(), userID, id)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.EventShareLinkResponse{URL: url})
}

// NewShareLink godoc
// @Summary  Replace the event's share link (organizers): the old one stops working
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventShareLinkResponse}
// @Router   /events/{id}/share-link [post]
func (h *EventHandler) NewShareLink(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	url, err := h.events.NewShareLink(c.Request.Context(), userID, id)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.EventShareLinkResponse{URL: url})
}

// RequestToJoin godoc
// @Summary  Ask to join a public event; its organizers approve or reject
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.JoinRequestStateDTO}
// @Failure  409 {object} base.BaseResponse "Already in, invited or asked; or errors.code request_cooldown with errors.retry_at"
// @Router   /events/{id}/requests [post]
func (h *EventHandler) RequestToJoin(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	request, err := h.events.RequestToJoin(c.Request.Context(), userID, id)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.JoinRequestStateDTO{Status: string(request.Status)})
}

// CancelRequest godoc
// @Summary  Withdraw your pending request to join
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/requests [delete]
func (h *EventHandler) CancelRequest(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	if err := h.events.CancelRequest(c.Request.Context(), userID, id); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

// ListRequests godoc
// @Summary  Pending requests to join, oldest first (organizers)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    q query string false "Name or username (a leading @ is fine)"
// @Param    min_age query int false "Youngest age"
// @Param    max_age query int false "Oldest age"
// @Param    gender query string false "Gender ID"
// @Param    page query int false "Page"
// @Param    page_size query int false "Page size"
// @Success  200 {object} base.BaseResponse{data=dtov1.JoinRequestPage}
// @Router   /events/{id}/requests [get]
func (h *EventHandler) ListRequests(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	filter := repository.JoinRequestFilter{Search: c.Query("q"), Page: pageOf(c)}
	for name, dst := range map[string]*int{"min_age": &filter.MinAge, "max_age": &filter.MaxAge} {
		if v := c.Query(name); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n < entities.MinimumAge || n > entities.MaximumAge {
				base.Error(c, http.StatusBadRequest, "Invalid "+name, nil)
				return
			}
			*dst = n
		}
	}
	if v := c.Query("gender"); v != "" {
		gender, err := uuid.Parse(v)
		if err != nil {
			base.Error(c, http.StatusBadRequest, "Invalid gender", nil)
			return
		}
		filter.GenderID = &gender
	}
	rows, total, err := h.events.Requests(c.Request.Context(), userID, id, filter)
	if err != nil {
		eventError(c, err)
		return
	}
	now := time.Now()
	items := make([]dtov1.JoinRequestItem, 0, len(rows))
	for _, r := range rows {
		item := dtov1.JoinRequestItem{
			ID: r.ID, CreatedAt: r.CreatedAt, Via: string(r.Via), UserID: r.UserID, EntityID: r.EntityID,
			Name: r.Name, Username: r.Username, Age: entities.AgeOf(r.DateOfBirth, now), IsVerified: r.VerifiedAt != nil,
		}
		if r.GenderName != "" {
			item.Gender = &dtov1.MasterItemResponse{Name: r.GenderName, Icon: r.GenderIcon}
		}
		if r.Photo != nil {
			item.PhotoURL = h.storage.MediaURL(r.Photo)
		}
		items = append(items, item)
	}
	base.OK(c, dtov1.JoinRequestPage{Items: items, Page: filter.Page.Number, PageSize: filter.Page.Size, Total: total})
}

// DecideRequests godoc
// @Summary  Approve or reject requests to join (organizers), one or many
// @Description  Approved people join at once, oldest request first; past the quota the rest stay pending (full).
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    request body dtov1.DecideRequestsRequest true "Requests and the answer"
// @Success  200 {object} base.BaseResponse{data=dtov1.DecideRequestsResponse}
// @Router   /events/{id}/requests/decide [post]
func (h *EventHandler) DecideRequests(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	var req dtov1.DecideRequestsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	out, err := h.events.DecideRequests(c.Request.Context(), userID, id, req.RequestIDs, *req.Approve)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.DecideRequestsResponse{Approved: len(out.Approved), Rejected: len(out.Rejected), Full: out.Full})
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

// PreviewShareLink godoc
// @Summary  The event a share link leads to, as you see it (a visitor if you are not in it)
// @Tags     events
// @Security BearerAuth
// @Param    token path string true "Link token"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventResponse}
// @Failure  404 {object} base.BaseResponse "The link was replaced, or the event is gone"
// @Router   /event-invites/links/{token} [get]
func (h *EventHandler) PreviewShareLink(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	view, err := h.events.PreviewShareLink(c.Request.Context(), userID, c.Param("token"))
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, h.eventResponse(view))
}

// RequestByShareLink godoc
// @Summary  Ask to join the event a share link leads to (public or private); its organizers approve or reject
// @Tags     events
// @Security BearerAuth
// @Param    token path string true "Link token"
// @Success  200 {object} base.BaseResponse{data=dtov1.JoinRequestStateDTO}
// @Failure  409 {object} base.BaseResponse "Already in, invited or asked; or errors.code request_cooldown with errors.retry_at"
// @Router   /event-invites/links/{token}/request [post]
func (h *EventHandler) RequestByShareLink(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	request, err := h.events.RequestByShareLink(c.Request.Context(), userID, c.Param("token"))
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.JoinRequestStateDTO{Status: string(request.Status)})
}
