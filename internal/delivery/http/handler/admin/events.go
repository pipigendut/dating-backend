package adminhandler

import (
	"context"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

func (h *Handler) toEvent(e *entities.Event, count *int64) admindto.EventResponse {
	out := admindto.EventResponse{
		ID: e.ID, Title: e.Title, Description: e.Description, Location: e.Location, City: e.City,
		StartsAt: e.StartsAt, EndsAt: e.EndsAt, Status: string(e.Status), Quota: e.Quota, MaxQuota: e.MaxQuota,
		PrimaryColor: e.PrimaryColor, SecondaryColor: e.SecondaryColor, Visibility: string(e.Visibility), ParticipantKind: string(e.ParticipantKind),
		ParticipantCount: count, CreatedAt: e.CreatedAt, PublishedAt: e.PublishedAt, StartedAt: e.StartedAt,
		EndedAt: e.EndedAt, CancelledAt: e.CancelledAt,
	}
	if e.Cover != nil {
		m := h.toMedia(e.Cover)
		out.Cover = &m
	}
	for _, o := range e.Organizers {
		item := admindto.EventOrganizerResponse{UserID: o.UserID, AddedAt: o.CreatedAt}
		if o.User != nil {
			item.Name = o.User.FullName
			if o.User.Email != nil {
				item.Email = *o.User.Email
			}
		}
		out.Organizers = append(out.Organizers, item)
	}
	return out
}

func (h *Handler) eventDetail(c *gin.Context, d *adminsvc.EventDetail, err error) {
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, h.toEvent(d.Event, &d.ParticipantCount))
}

func eventInput(r admindto.SaveEventRequest) adminsvc.SaveEventInput {
	return adminsvc.SaveEventInput{
		Title: r.Title, Description: r.Description, Location: r.Location, City: r.City, StartsAt: r.StartsAt, EndsAt: r.EndsAt,
		Quota: r.Quota, MaxQuota: r.MaxQuota, PrimaryColor: r.PrimaryColor, SecondaryColor: r.SecondaryColor,
		Visibility: entities.EventVisibility(r.Visibility), CoverMediaID: r.CoverMediaID,
	}
}

// ListEvents godoc
// @Summary  Events, newest start first
// @Tags     admin-events
// @Security AdminBearer
// @Param    status query string false "draft, published, ongoing, ended or cancelled"
// @Param    search query string false "Title contains"
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.EventResponse]}
// @Router   /events [get]
func (h *Handler) ListEvents(c *gin.Context) {
	p := page(c)
	events, total, err := h.svc.Events.List(c.Request.Context(), repository.EventFilter{
		Status: entities.EventStatus(c.Query("status")), Search: c.Query("search"), Page: p,
	})
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(events, func(e *entities.Event) admindto.EventResponse { return h.toEvent(e, nil) }), p, total))
}

// GetEvent godoc
// @Summary  One event with its organizers and participant count
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=admindto.EventResponse}
// @Router   /events/{id} [get]
func (h *Handler) GetEvent(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	d, err := h.svc.Events.Get(c.Request.Context(), id)
	h.eventDetail(c, d, err)
}

// CreateEvent godoc
// @Summary  Create a draft event
// @Tags     admin-events
// @Security AdminBearer
// @Param    request body admindto.SaveEventRequest true "Event"
// @Success  200 {object} base.BaseResponse{data=admindto.EventResponse}
// @Router   /events [post]
func (h *Handler) CreateEvent(c *gin.Context) {
	var req admindto.SaveEventRequest
	if !bind(c, &req) {
		return
	}
	d, err := h.svc.Events.Create(c.Request.Context(), actor(c), eventInput(req))
	h.eventDetail(c, d, err)
}

// UpdateEvent godoc
// @Summary  Edit an event
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Param    request body admindto.SaveEventRequest true "Event"
// @Success  200 {object} base.BaseResponse{data=admindto.EventResponse}
// @Router   /events/{id} [put]
func (h *Handler) UpdateEvent(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.SaveEventRequest
	if !bind(c, &req) {
		return
	}
	d, err := h.svc.Events.Update(c.Request.Context(), actor(c), id, eventInput(req))
	h.eventDetail(c, d, err)
}

type eventMove func(ctx context.Context, actor adminsvc.Actor, id uuid.UUID) (*adminsvc.EventDetail, error)

func (h *Handler) moveEvent(c *gin.Context, move eventMove) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	d, err := move(c.Request.Context(), actor(c), id)
	h.eventDetail(c, d, err)
}

// PublishEvent godoc
// @Summary  Publish a draft (needs an organizer); organizers can then invite
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=admindto.EventResponse}
// @Router   /events/{id}/publish [post]
func (h *Handler) PublishEvent(c *gin.Context) { h.moveEvent(c, h.svc.Events.Publish) }

// StartEvent godoc
// @Summary  Start a published event (normally done by its organizers)
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=admindto.EventResponse}
// @Router   /events/{id}/start [post]
func (h *Handler) StartEvent(c *gin.Context) { h.moveEvent(c, h.svc.Events.Start) }

// EndEvent godoc
// @Summary  End a running event (normally done by its organizers)
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=admindto.EventResponse}
// @Router   /events/{id}/end [post]
func (h *Handler) EndEvent(c *gin.Context) { h.moveEvent(c, h.svc.Events.End) }

// CancelEvent godoc
// @Summary  Cancel an event that has not ended
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=admindto.EventResponse}
// @Router   /events/{id}/cancel [post]
func (h *Handler) CancelEvent(c *gin.Context) { h.moveEvent(c, h.svc.Events.Cancel) }

// AddEventOrganizer godoc
// @Summary  Make a user an organizer of the event
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Param    request body admindto.EventOrganizerRequest true "User"
// @Success  200 {object} base.BaseResponse{data=admindto.EventResponse}
// @Router   /events/{id}/organizers [post]
func (h *Handler) AddEventOrganizer(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	var req admindto.EventOrganizerRequest
	if !bind(c, &req) {
		return
	}
	d, err := h.svc.Events.AddOrganizer(c.Request.Context(), actor(c), id, req.UserID)
	h.eventDetail(c, d, err)
}

// RemoveEventOrganizer godoc
// @Summary  Remove an organizer from the event
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Param    user_id path string true "User ID"
// @Success  200 {object} base.BaseResponse{data=admindto.EventResponse}
// @Router   /events/{id}/organizers/{user_id} [delete]
func (h *Handler) RemoveEventOrganizer(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	userID, ok := pathID(c, "user_id")
	if !ok {
		return
	}
	d, err := h.svc.Events.RemoveOrganizer(c.Request.Context(), actor(c), id, userID)
	h.eventDetail(c, d, err)
}

// ListEventParticipants godoc
// @Summary  The event's participants
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.EventParticipantResponse]}
// @Router   /events/{id}/participants [get]
func (h *Handler) ListEventParticipants(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	p := page(c)
	rows, total, err := h.svc.Events.Participants(c.Request.Context(), id, p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(rows, func(r *repository.EventParticipantRow) admindto.EventParticipantResponse {
		out := admindto.EventParticipantResponse{
			EntityID: r.EntityID, Type: r.EntityType, UserID: r.UserID, Name: r.Name, Age: entities.AgeOf(r.DateOfBirth, time.Now()),
			IsVerified: r.VerifiedAt != nil, JoinedAt: r.JoinedAt,
		}
		if r.Photo != nil {
			out.PhotoURL = h.svc.Media.URL(r.Photo)
		}
		return out
	}), p, total))
}

// RemoveEventParticipant godoc
// @Summary  Take a participant out of the event
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Param    entity_id path string true "Participant's entity ID"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/participants/{entity_id} [delete]
func (h *Handler) RemoveEventParticipant(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	entityID, ok := pathID(c, "entity_id")
	if !ok {
		return
	}
	if err := h.svc.Events.RemoveParticipant(c.Request.Context(), actor(c), id, entityID); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}

// ListEventInvites godoc
// @Summary  The event's invites and links
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.EventInviteResponse]}
// @Router   /events/{id}/invites [get]
func (h *Handler) ListEventInvites(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	p := page(c)
	invites, total, err := h.svc.Events.Invites(c.Request.Context(), id, p)
	if err != nil {
		fail(c, err)
		return
	}
	now := time.Now()
	person := func(u *entities.User) *admindto.EventPerson {
		if u == nil {
			return nil
		}
		return &admindto.EventPerson{UserID: u.ID, Name: u.FullName}
	}
	base.OK(c, paginated(mapEach(invites, func(i *entities.EventInvite) admindto.EventInviteResponse {
		return admindto.EventInviteResponse{
			ID: i.ID, Status: string(i.Status),
			Expired:   i.Status == entities.EventInvitePending && !now.Before(i.ExpiresAt),
			CreatedAt: i.CreatedAt, ExpiresAt: i.ExpiresAt, Invitee: person(i.Invitee),
		}
	}), p, total))
}

// ListEventResults godoc
// @Summary  The frozen ranking of an ended event
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.EventResultResponse]}
// @Router   /events/{id}/results [get]
func (h *Handler) ListEventResults(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	p := page(c)
	rows, total, err := h.svc.Events.Results(c.Request.Context(), id, p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(rows, func(r *repository.EventResultRow) admindto.EventResultResponse {
		out := admindto.EventResultResponse{Rank: r.Rank, Likes: r.Likes, EntityID: r.EntityID, UserID: r.UserID, Name: r.Name, ReachedAt: r.ReachedAt}
		if r.Photo != nil {
			out.PhotoURL = h.svc.Media.URL(r.Photo)
		}
		return out
	}), p, total))
}

// ListEventComments godoc
// @Summary  Every comment of the event, newest first (deleted ones included)
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=admindto.Paginated[admindto.EventCommentResponse]}
// @Router   /events/{id}/comments [get]
func (h *Handler) ListEventComments(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	p := page(c)
	rows, total, err := h.svc.Events.Comments(c.Request.Context(), id, p)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, paginated(mapEach(rows, func(r *repository.EventCommentRow) admindto.EventCommentResponse {
		out := admindto.EventCommentResponse{
			ID: r.ID, ParentID: r.ParentID, Body: r.Body, CreatedAt: r.CreatedAt,
			Author:         admindto.EventPerson{UserID: r.AuthorUserID, Name: r.AuthorName},
			TargetEntityID: r.TargetEntityID, TargetName: r.TargetName, DeletedAt: r.DeletedAt,
		}
		switch {
		case r.DeletedByAdminID != nil:
			out.DeletedBy = "admin"
		case r.DeletedByUserID != nil && *r.DeletedByUserID == r.AuthorUserID:
			out.DeletedBy = "author"
		case r.DeletedByUserID != nil:
			out.DeletedBy = "organizer or profile owner"
		}
		return out
	}), p, total))
}

// DeleteEventComment godoc
// @Summary  Delete a comment of the event
// @Tags     admin-events
// @Security AdminBearer
// @Param    id path string true "Event ID"
// @Param    comment_id path string true "Comment ID"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/comments/{comment_id} [delete]
func (h *Handler) DeleteEventComment(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	commentID, ok := pathID(c, "comment_id")
	if !ok {
		return
	}
	if err := h.svc.Events.DeleteComment(c.Request.Context(), actor(c), id, commentID); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}
