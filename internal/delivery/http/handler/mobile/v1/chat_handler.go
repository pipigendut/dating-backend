package v1

import (
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"

	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	"github.com/pipigendut/dating-backend/internal/delivery/http/mapper"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/services"
)

var chatLogger = logging.Component("chat")

// chatAccessErrorStatus maps conversation access errors to an HTTP status.
func chatAccessErrorStatus(err error) (int, bool) {
	switch {
	case errors.Is(err, services.ErrNotConversationParticipant):
		return http.StatusForbidden, true
	case errors.Is(err, services.ErrConversationNotFound):
		return http.StatusNotFound, true
	case errors.Is(err, services.ErrInvalidMessage):
		return http.StatusBadRequest, true
	case errors.Is(err, services.ErrBlocked), errors.Is(err, services.ErrEventChatClosed):
		return http.StatusForbidden, true
	case errors.Is(err, services.ErrTooManyMessages):
		return http.StatusTooManyRequests, true
	}
	return 0, false
}

type ChatHandler struct {
	chatService    services.ChatService
	presence       services.PresenceService
	swipeService   services.SwipeService // Now needed if we want to get conversation for a match
	storageService storageUsecase
	users          userGetter
}

func NewChatHandler(chatSvc services.ChatService, presence services.PresenceService, swipeSvc services.SwipeService, storageService storageUsecase, users userGetter) *ChatHandler {
	return &ChatHandler{
		chatService:    chatSvc,
		presence:       presence,
		swipeService:   swipeSvc,
		storageService: storageService,
		users:          users,
	}
}

// GetConversations godoc
// @Summary      Get user conversations (Active)
// @Description  Fetches a list of chat conversations with existing messages for the authenticated user.
// @Tags         chat
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        limit  query     int  false  "Limit (default 20)"
// @Param        cursor query     string false "Cursor (RFC3339 time format)"
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.ConversationResponse} "Conversations list"
// @Router       /chat/conversations [get]
func (h *ChatHandler) GetConversations(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	var cursor *time.Time
	if c.Query("cursor") != "" {
		if t, err := time.Parse(time.RFC3339, c.Query("cursor")); err == nil {
			cursor = &t
		}
	}

	convs, err := h.chatService.GetConversations(c.Request.Context(), userID, limit, cursor)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get conversations", err.Error())
		return
	}

	viewer, ok := viewerOf(c, h.users)
	if !ok {
		return
	}
	resp := make([]dtov1.ConversationResponse, len(convs))
	for i, conv := range convs {
		unreadCount, _ := h.chatService.GetUnreadCount(c.Request.Context(), userID, conv.ID)

		isTyping, _ := h.chatService.IsTyping(c.Request.Context(), conv.ID, userID) // Simplified

		resp[i] = mapper.ToConversationResponse(&conv, userID, viewer, unreadCount, isTyping, h.storageService)
	}
	if err := h.attachPresence(c, userID, resp); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get conversations", err.Error())
		return
	}

	base.OK(c, resp)
}

// GetMessages godoc
// @Summary      Get conversation messages
// @Description  A page of the conversation's messages, newest first. Without before: the latest (and they are marked read). With before (a message id): those sent before it. A page shorter than limit is the last.
// @Tags         chat
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        id     path      string  true  "Conversation ID"
// @Param        limit  query     int     false "Limit (default 50, at most 100)"
// @Param        before query     string  false "Message ID: the page before it"
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.MessageResponse} "Message history"
// @Router       /chat/conversations/{id}/messages [get]
func (h *ChatHandler) GetMessages(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)
	convID, err := uuid.Parse(c.Param("id"))
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid conversation ID", err.Error())
		return
	}

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "50"))
	var before *uuid.UUID
	if raw := c.Query("before"); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			base.Error(c, http.StatusBadRequest, "Invalid before: a message ID", err.Error())
			return
		}
		before = &id
	}

	msgs, err := h.chatService.GetMessages(c.Request.Context(), userID, convID, limit, before)
	if err != nil {
		if status, ok := chatAccessErrorStatus(err); ok {
			base.Error(c, status, "Failed to get messages", err.Error())
			return
		}
		base.Error(c, http.StatusInternalServerError, "Failed to get messages", err.Error())
		return
	}

	if before == nil && len(msgs) > 0 {
		if err := h.chatService.SendReadReceipt(c.Request.Context(), userID, convID, msgs[0].ID); err != nil {
			chatLogger.ErrorContext(c.Request.Context(), "read receipt not sent", "error", err)
		}
	}

	resp := make([]dtov1.MessageResponse, len(msgs))
	for i, msg := range msgs {
		resp[i] = mapper.ToMessageResponse(&msg, userID, h.storageService)
	}

	base.OK(c, resp)
}

// GetNewMatches godoc
// @Summary      Get new matches (no messages)
// @Description  Returns a paginated list of conversations with no messages, intended for the "New Matches" horizontal row.
// @Tags         chat
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        limit  query     int  false  "Limit (default 20)"
// @Param        cursor query     string false "Cursor (RFC3339 time format)"
// @Success      200  {object}  base.BaseResponse{data=[]dtov1.ConversationResponse} "New matches list"
// @Router       /chat/new-matches [get]
func (h *ChatHandler) GetNewMatches(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	limit, _ := strconv.Atoi(c.DefaultQuery("limit", "20"))
	var cursor *time.Time
	if c.Query("cursor") != "" {
		if t, err := time.Parse(time.RFC3339, c.Query("cursor")); err == nil {
			cursor = &t
		}
	}

	matches, err := h.chatService.GetNewMatches(c.Request.Context(), userID, limit, cursor)
	if err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get new matches", err.Error())
		return
	}

	viewer, ok := viewerOf(c, h.users)
	if !ok {
		return
	}
	resp := make([]dtov1.ConversationResponse, len(matches))
	for i, match := range matches {
		resp[i] = mapper.ToConversationResponse(&match, userID, viewer, 0, false, h.storageService)
	}
	if err := h.attachPresence(c, userID, resp); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get new matches", err.Error())
		return
	}

	base.OK(c, resp)
}

// GetConversationByMatch godoc
// @Summary      Get conversation by match ID
// @Description  Fetches the conversation associated with a specific match ID.
// @Tags         chat
// @Accept       json
// @Produce      json
// @Security     BearerAuth
// @Param        matchId path string true "Match ID"
// @Success      200  {object}  base.BaseResponse{data=dtov1.ConversationResponse} "Conversation details"
// @Router       /chat/conversations/match/{matchId} [get]
func (h *ChatHandler) GetConversationByMatch(c *gin.Context) {
	userID := c.MustGet("userID").(uuid.UUID)

	matchIDStr := c.Param("matchId")
	matchID, err := uuid.Parse(matchIDStr)
	if err != nil {
		base.Error(c, http.StatusBadRequest, "Invalid match ID", err.Error())
		return
	}

	conv, err := h.chatService.GetConversationByMatchID(c.Request.Context(), userID, matchID)
	if err != nil {
		if errors.Is(err, services.ErrNotConversationParticipant) {
			base.Error(c, http.StatusForbidden, "Conversation not accessible", err.Error())
			return
		}
		base.Error(c, http.StatusNotFound, "Conversation not found", err.Error())
		return
	}

	viewer, ok := viewerOf(c, h.users)
	if !ok {
		return
	}
	resp := []dtov1.ConversationResponse{mapper.ToConversationResponse(conv, userID, viewer, 0, false, h.storageService)}
	if err := h.attachPresence(c, userID, resp); err != nil {
		base.Error(c, http.StatusInternalServerError, "Failed to get the conversation", err.Error())
		return
	}
	base.OK(c, resp[0])
}

// attachPresence adds the other person's activity to the conversations
// where the user may see it.
func (h *ChatHandler) attachPresence(c *gin.Context, userID uuid.UUID, convs []dtov1.ConversationResponse) error {
	ids := make([]uuid.UUID, len(convs))
	for i := range convs {
		ids[i] = convs[i].ID
	}
	presence, err := h.presence.ForConversations(c.Request.Context(), userID, ids)
	if err != nil {
		return err
	}
	for i := range convs {
		if p, ok := presence[convs[i].ID]; ok {
			convs[i].Presence = &dtov1.PresenceResponse{UserID: p.UserID, Online: p.Online, LastActiveAt: p.LastActiveAt}
		}
	}
	return nil
}
