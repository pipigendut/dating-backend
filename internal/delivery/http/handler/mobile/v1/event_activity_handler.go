package v1

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/delivery/http/mapper"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/services"
)

func (h *EventHandler) card(p *repository.EventPersonRow) dtov1.EventPersonCard {
	out := dtov1.EventPersonCard{EntityID: p.EntityID, UserID: p.UserID, Name: p.Name, Age: entities.AgeOf(p.DateOfBirth, time.Now()), IsVerified: p.VerifiedAt != nil}
	if p.Photo != nil {
		out.PhotoURL = h.storage.MediaURL(p.Photo)
	}
	return out
}

func (h *EventHandler) match(m *repository.EventMatchRow) *dtov1.EventMatchResponse {
	if m == nil {
		return nil
	}
	return &dtov1.EventMatchResponse{
		MatchID: m.MatchID, MatchedAt: m.MatchedAt, Person: h.card(&m.EventPersonRow),
		ConversationID: m.ConversationID, LastMessage: m.LastMessage, LastMessageAt: m.LastMessageAt,
	}
}

// eventAndEntity reads the :id and :entity_id path parameters.
func eventAndEntity(c *gin.Context) (uuid.UUID, uuid.UUID, bool) {
	id, ok := pathUUID(c, "id")
	if !ok {
		return uuid.Nil, uuid.Nil, false
	}
	entityID, ok := pathUUID(c, "entity_id")
	return id, entityID, ok
}

// GetParticipant godoc
// @Summary  A participant's profile inside the event
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    entity_id path string true "Participant's entity ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventProfileResponse}
// @Router   /events/{id}/participants/{entity_id} [get]
func (h *EventHandler) GetParticipant(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, entityID, ok := eventAndEntity(c)
	if !ok {
		return
	}
	p, err := h.events.Profile(c.Request.Context(), userID, id, entityID)
	if err != nil {
		eventError(c, err)
		return
	}
	viewer, ok := viewerOf(c, h.users)
	if !ok {
		return
	}
	base.OK(c, dtov1.EventProfileResponse{
		EntityID: p.EntityID, Profile: mapper.ToPublicProfileResponse(p.User, viewer, h.storage), LikedByMe: p.LikedByMe,
		ConversationID: p.ConversationID, Match: h.match(p.Match),
	})
}

// LikeParticipant godoc
// @Summary  Like a participant (once)
// @Description A mutual like is a match, kept secret until the event ends: the answer is the same either way.
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    entity_id path string true "Participant's entity ID"
// @Success  200 {object} base.BaseResponse
// @Failure  409 {object} base.BaseResponse "The event is not running"
// @Router   /events/{id}/participants/{entity_id}/like [post]
func (h *EventHandler) LikeParticipant(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, entityID, ok := eventAndEntity(c)
	if !ok {
		return
	}
	if err := h.events.Like(c.Request.Context(), userID, id, entityID); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

// OpenChat godoc
// @Summary  Your chat with a participant, started if needed (no match needed)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    entity_id path string true "Participant's entity ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.OpenEventChatResponse}
// @Failure  409 {object} base.BaseResponse "The event is not running"
// @Router   /events/{id}/participants/{entity_id}/chat [post]
func (h *EventHandler) OpenChat(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, entityID, ok := eventAndEntity(c)
	if !ok {
		return
	}
	conv, err := h.events.OpenChat(c.Request.Context(), userID, id, entityID)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.OpenEventChatResponse{ConversationID: conv})
}

// ListChats godoc
// @Summary  Your chats in the event, most recent first
// @Description Whether you matched is shown once the event has ended; then only chats with your matches stay open.
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=[]dtov1.EventChatResponse}
// @Router   /events/{id}/chats [get]
func (h *EventHandler) ListChats(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	rows, err := h.events.Chats(c.Request.Context(), userID, id)
	if err != nil {
		eventError(c, err)
		return
	}
	out := make([]dtov1.EventChatResponse, 0, len(rows))
	for i := range rows {
		r := &rows[i]
		out = append(out, dtov1.EventChatResponse{
			ConversationID: r.ConversationID, Person: h.card(&r.EventPersonRow), LastMessage: r.LastMessage,
			LastMessageAt: r.LastMessageAt, Matched: r.Matched, Open: r.Open,
		})
	}
	base.OK(c, out)
}

// ListMatchPairs godoc
// @Summary  Every match in the event, for its organizers
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    q query string false "Part of either name"
// @Param    page query int false "Page (from 1)"
// @Param    page_size query int false "Page size"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventMatchPairPage}
// @Failure  403 {object} base.BaseResponse "Not an organizer"
// @Router   /events/{id}/match-pairs [get]
func (h *EventHandler) ListMatchPairs(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	page := pageOf(c)
	rows, total, stats, err := h.events.MatchPairs(c.Request.Context(), userID, id, c.Query("q"), page)
	if err != nil {
		eventError(c, err)
		return
	}
	items := make([]dtov1.EventMatchPair, 0, len(rows))
	for i := range rows {
		items = append(items, dtov1.EventMatchPair{
			MatchID: rows[i].MatchID, MatchedAt: rows[i].MatchedAt, A: h.card(&rows[i].A), B: h.card(&rows[i].B),
		})
	}
	base.OK(c, dtov1.EventMatchPairPage{
		Items: items, Page: page.Number, PageSize: page.Size, Total: total,
		Matches: stats.Matches, WithMatch: stats.WithMatch, Participants: stats.Participants,
	})
}

// UnlikeParticipant godoc
// @Summary  Take a like back; a match ends with it (the chat stays)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    entity_id path string true "Participant's entity ID"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/participants/{entity_id}/like [delete]
func (h *EventHandler) UnlikeParticipant(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, entityID, ok := eventAndEntity(c)
	if !ok {
		return
	}
	if err := h.events.Unlike(c.Request.Context(), userID, id, entityID); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

// ListMatches godoc
// @Summary  Your matches in the event, with their chats (empty until the event ends)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=[]dtov1.EventMatchResponse}
// @Router   /events/{id}/matches [get]
func (h *EventHandler) ListMatches(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	rows, err := h.events.Matches(c.Request.Context(), userID, id)
	if err != nil {
		eventError(c, err)
		return
	}
	out := make([]dtov1.EventMatchResponse, 0, len(rows))
	for i := range rows {
		out = append(out, *h.match(&rows[i]))
	}
	base.OK(c, out)
}

func (h *EventHandler) comment(r *repository.EventCommentRow, canDelete map[uuid.UUID]bool) dtov1.EventCommentResponse {
	uid := r.AuthorUserID
	author := repository.EventPersonRow{EntityID: r.AuthorEntityID, UserID: &uid, Name: r.AuthorName, Photo: r.AuthorPhoto}
	out := dtov1.EventCommentResponse{
		ID: r.ID, ParentID: r.ParentID, Body: r.Body, CreatedAt: r.CreatedAt, Author: h.card(&author), CanDelete: canDelete[r.ID],
	}
	for i := range r.Replies {
		out.Replies = append(out.Replies, h.comment(&r.Replies[i], canDelete))
	}
	return out
}

// ListComments godoc
// @Summary  Comments on a participant's profile, oldest first, with replies
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    entity_id path string true "Participant's entity ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventCommentPage}
// @Router   /events/{id}/participants/{entity_id}/comments [get]
func (h *EventHandler) ListComments(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, entityID, ok := eventAndEntity(c)
	if !ok {
		return
	}
	page := pageOf(c)
	list, err := h.events.Comments(c.Request.Context(), userID, id, entityID, page)
	if err != nil {
		eventError(c, err)
		return
	}
	items := make([]dtov1.EventCommentResponse, 0, len(list.Rows))
	for i := range list.Rows {
		items = append(items, h.comment(&list.Rows[i], list.CanDelete))
	}
	base.OK(c, dtov1.EventCommentPage{Items: items, Page: page.Number, PageSize: page.Size, Total: list.Total})
}

// AddComment godoc
// @Summary  Comment on a participant's profile, or reply to a comment (one level)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    entity_id path string true "Participant's entity ID"
// @Param    request body dtov1.AddEventCommentRequest true "Comment"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventCommentResponse}
// @Router   /events/{id}/participants/{entity_id}/comments [post]
func (h *EventHandler) AddComment(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, entityID, ok := eventAndEntity(c)
	if !ok {
		return
	}
	var req dtov1.AddEventCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	comment, err := h.events.AddComment(c.Request.Context(), userID, id, entityID, req.ParentID, req.Body)
	if err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, dtov1.EventCommentResponse{ID: comment.ID, ParentID: comment.ParentID, Body: comment.Body, CreatedAt: comment.CreatedAt, CanDelete: true})
}

// DeleteComment godoc
// @Summary  Delete a comment (its author, the profile's owner, or an organizer)
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    comment_id path string true "Comment ID"
// @Success  200 {object} base.BaseResponse
// @Router   /events/{id}/comments/{comment_id} [delete]
func (h *EventHandler) DeleteComment(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	commentID, ok := pathUUID(c, "comment_id")
	if !ok {
		return
	}
	if err := h.events.DeleteComment(c.Request.Context(), userID, id, commentID); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

// ReportComment godoc
// @Summary  Report a comment's author, with the comment as evidence
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Param    comment_id path string true "Comment ID"
// @Param    request body dtov1.ReportEventCommentRequest true "Reason"
// @Success  200 {object} base.BaseResponse
// @Failure  409 {object} base.BaseResponse "already_reported: your report on its author is still open"
// @Router   /events/{id}/comments/{comment_id}/report [post]
func (h *EventHandler) ReportComment(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	commentID, ok := pathUUID(c, "comment_id")
	if !ok {
		return
	}
	var req dtov1.ReportEventCommentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid request", err.Error())
		return
	}
	if err := h.events.ReportComment(c.Request.Context(), userID, id, commentID, entities.ReportReason(req.Reason), req.Details); err != nil {
		eventError(c, err)
		return
	}
	base.OK(c, nil)
}

func (h *EventHandler) result(res *services.Results, r *repository.EventResultRow) *dtov1.EventResultResponse {
	if r == nil {
		return nil
	}
	out := &dtov1.EventResultResponse{Rank: r.Rank, Person: h.card(&r.EventPersonRow)}
	if res.ShowsLikes(r.Rank) {
		likes := r.Likes
		out.Likes = &likes
	}
	return out
}

// GetResults godoc
// @Summary  The ranking of an ended event
// @Description For a participant: the top 10 and their own place, with like counts of the first 2 places only (likes is null below). For an organizer: every place and count, paged.
// @Tags     events
// @Security BearerAuth
// @Param    id path string true "Event ID"
// @Success  200 {object} base.BaseResponse{data=dtov1.EventResultsResponse}
// @Failure  409 {object} base.BaseResponse "The event has not ended"
// @Router   /events/{id}/results [get]
func (h *EventHandler) GetResults(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	id, ok := pathUUID(c, "id")
	if !ok {
		return
	}
	page := pageOf(c)
	res, err := h.events.Results(c.Request.Context(), userID, id, page)
	if err != nil {
		eventError(c, err)
		return
	}
	out := dtov1.EventResultsResponse{Total: res.Total, Page: page.Number, PageSize: page.Size, Mine: h.result(res, res.Mine)}
	if res.Mine != nil {
		out.Page, out.PageSize = 1, services.ResultsTopN
	}
	for i := range res.Rows {
		out.Items = append(out.Items, *h.result(res, &res.Rows[i]))
	}
	if out.Items == nil {
		out.Items = []dtov1.EventResultResponse{}
	}
	base.OK(c, out)
}
