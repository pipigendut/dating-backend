package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/repository"
	wsmsg "github.com/pipigendut/dating-backend/internal/websocket/message"
	"gorm.io/gorm"
)

var chatLogger = logging.Component("chat")

type ChatService interface {
	SendMessage(ctx context.Context, senderID, conversationID uuid.UUID, messageType entities.MessageType, content string, metadata *entities.MessageMetadata, mediaID *uuid.UUID) error
	SendTypingEvent(ctx context.Context, userID, conversationID uuid.UUID, isTyping bool) error
	SendReadReceipt(ctx context.Context, userID, conversationID, messageID uuid.UUID) error

	// Queries
	GetConversations(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error)
	GetNewMatches(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error)
	GetUnreadCount(ctx context.Context, userID, conversationID uuid.UUID) (int, error)
	IsTyping(ctx context.Context, conversationID, userID uuid.UUID) (bool, error)
	// GetMessages is a page of a conversation's messages, newest first: the
	// latest limit, or the limit sent before the message before.
	GetMessages(ctx context.Context, userID, conversationID uuid.UUID, limit int, before *uuid.UUID) ([]entities.Message, error)
	GetConversationByMatchID(ctx context.Context, userID, matchID uuid.UUID) (*entities.Conversation, error)

	// NotifyBlockChange pushes the new lock state of the affected
	// conversations to their participants.
	NotifyBlockChange(ctx context.Context, userID, entityID uuid.UUID)

	// SendToUser delivers an event to every connection of a user.
	SendToUser(ctx context.Context, userID uuid.UUID, event wsmsg.WSEvent)
}

// chatMedia is what the chat needs from the media service: claiming an
// uploaded attachment for a message and resolving its URL.
type chatMedia interface {
	Attach(ctx context.Context, mediaID uuid.UUID, ownerID uuid.UUID, purpose entities.MediaPurpose) (*entities.Media, error)
	MediaURL(media *entities.Media) string
}

// localBroadcaster sends an event to a user's sockets on this instance; the
// WebSocket hub implements it.
type localBroadcaster interface {
	BroadcastEvent(event wsmsg.WSEvent, targetUserID uuid.UUID)
}

// MessageLimiter caps how fast one user sends chat messages, over every path
// (WebSocket, GIF endpoint). middleware.RateLimiter implements it; nil allows all.
type MessageLimiter interface {
	Allow(ctx context.Context, scope, subject string) (bool, time.Duration)
}

// chatMessageScopes are the per-user limits on sending messages; their numbers
// are in internal/ratelimit/defaults.go.
var chatMessageScopes = []string{"chat-message", "chat-message-hour"}

// FeatureSendPhotos is the plan feature for sending photos in
// chats; GIFs and text are for everyone.
const FeatureSendPhotos = "send_photos"

// planFeatures tells whether a user's plan includes a feature.
type planFeatures interface {
	HasFeature(ctx context.Context, userID uuid.UUID, featureKey string) (bool, interface{}, error)
}

type chatService struct {
	plans     planFeatures
	limiter   MessageLimiter
	media     chatMedia
	repo      repository.ChatRepository
	userRepo  repository.UserRepository
	swipeRepo repository.SwipeRepository
	redisRepo repository.RedisRepository
	notifySvc NotificationService
	hub       localBroadcaster
}

// NewChatService builds the chat service. plans decides who may send photos
// (FeatureSendPhotos); nil lets everyone (tests).
func NewChatService(repo repository.ChatRepository, userRepo repository.UserRepository, swipeRepo repository.SwipeRepository, redisRepo repository.RedisRepository, notifySvc NotificationService, hub localBroadcaster, media chatMedia, limiter MessageLimiter, plans planFeatures) ChatService {
	return &chatService{
		plans:     plans,
		limiter:   limiter,
		media:     media,
		repo:      repo,
		userRepo:  userRepo,
		swipeRepo: swipeRepo,
		redisRepo: redisRepo,
		notifySvc: notifySvc,
		hub:       hub,
	}
}

// allowMessage applies the per-user message limits.
func (s *chatService) allowMessage(ctx context.Context, senderID uuid.UUID) error {
	if s.limiter == nil || isNilInterface(s.limiter) {
		return nil
	}
	subject := senderID.String()
	for _, scope := range chatMessageScopes {
		if ok, retry := s.limiter.Allow(ctx, scope, subject); !ok {
			return &TooManyMessagesError{RetryAfter: retry}
		}
	}
	return nil
}

// participantsFor returns the user IDs in a conversation after verifying that
// userID is one of them. Every action on a conversation goes through it. It
// reads only the participant list, since typing events call it constantly.
func (s *chatService) participantsFor(ctx context.Context, conversationID, userID uuid.UUID) ([]uuid.UUID, error) {
	participants, err := s.repo.GetParticipantIDs(ctx, conversationID)
	if err != nil {
		return nil, err
	}
	// A conversation always has participants, so none means it does not exist.
	if len(participants) == 0 {
		return nil, ErrConversationNotFound
	}
	for _, id := range participants {
		if id == userID {
			return participants, nil
		}
	}
	return nil, ErrNotConversationParticipant
}

func (s *chatService) SendToUser(ctx context.Context, userID uuid.UUID, event wsmsg.WSEvent) {
	s.deliver(ctx, userID, event)
}

// deliver sends an event to a user's connections on every instance of the app.
// Redis pub/sub is the one delivery path: each instance, including this one,
// listens to it and forwards to its local sockets. Only when publishing fails
// is the event handed to the local hub directly, so a Redis outage degrades to
// single-instance delivery instead of losing events. (Doing both, as before,
// delivered everything twice.)
func (s *chatService) deliver(ctx context.Context, targetUserID uuid.UUID, event wsmsg.WSEvent) {
	err := s.redisRepo.PublishEvent(ctx, "chat:events", struct {
		TargetUserID uuid.UUID     `json:"target_user_id"`
		Event        wsmsg.WSEvent `json:"event"`
	}{
		TargetUserID: targetUserID,
		Event:        event,
	})
	if err != nil {
		chatLogger.WarnContext(ctx, "chat event not published, delivering locally", "error", err)
		s.hub.BroadcastEvent(event, targetUserID)
	}
}

func (s *chatService) SendMessage(ctx context.Context, senderID, conversationID uuid.UUID, messageType entities.MessageType, content string, metadata *entities.MessageMetadata, mediaID *uuid.UUID) error {
	participants, err := s.participantsFor(ctx, conversationID, senderID)
	if err != nil {
		return err
	}
	if err := s.requireNotBlocked(ctx, senderID, conversationID); err != nil {
		return err
	}
	if err := s.requireEventChatOpen(ctx, senderID, conversationID); err != nil {
		return err
	}
	// Counted only for messages that could be sent, so a refused one (blocked,
	// closed) does not use up the allowance.
	if err := s.allowMessage(ctx, senderID); err != nil {
		return err
	}

	media, err := s.messageAttachment(ctx, senderID, messageType, content, mediaID)
	if err != nil {
		return err
	}

	// 1. Save to DB
	msg := &entities.Message{
		ConversationID: conversationID,
		SenderID:       senderID,
		Type:           messageType,
		Content:        content,
		Status:         entities.MessageStatusSent,
	}
	if media != nil {
		msg.MediaID = &media.ID
	}
	if metadata != nil {
		msg.Metadata = *metadata
	}
	msg.ID = uuid.New()
	if err := s.repo.CreateMessage(ctx, msg); err != nil {
		return err
	}

	// 2. Update conversation last message
	if err := s.repo.UpdateConversationLastMessage(ctx, conversationID, msg.ID, time.Now()); err != nil {
		chatLogger.ErrorContext(ctx, "conversation last message not updated", "error", err)
	}

	// 3. Redis: Increment unread count for todos participants except sender
	for _, participantID := range participants {
		if participantID != senderID {
			if _, err := s.redisRepo.IncrementUnreadCount(ctx, participantID, conversationID); err != nil {
				chatLogger.ErrorContext(ctx, "unread count not incremented", "error", err)
			}
		}
	}

	// 4. Broadcast to Hub (Real-time)
	payload := wsmsg.MessagePayload{
		ID:             msg.ID,
		ConversationID: conversationID,
		SenderID:       senderID,
		Content:        content,
		Type:           string(messageType),
		Metadata:       msg.Metadata,
		CreatedAt:      msg.CreatedAt.Format(time.RFC3339),
		Media:          s.mediaPayload(media),
	}
	payload.SenderName, payload.SenderPhotoURL = s.sender(senderID)
	event := wsmsg.WSEvent{
		Type:           wsmsg.EventReceiveMessage,
		ConversationID: &conversationID,
		Payload:        payload,
	}

	for _, participantID := range participants {
		// Deliver to everyone, including the sender's other devices
		s.deliver(ctx, participantID, event)
	}

	// 5. Push Notification (Debounced)
	if err := s.notifySvc.TriggerChatNotification(ctx, conversationID, msg.ID); err != nil {
		chatLogger.ErrorContext(ctx, "notification not triggered", "error", err)
	}

	return nil
}

// messageAttachment validates a message's shape for its type and, for image
// messages, claims the uploaded media for the sender. It returns nil
// media for message types that carry none.
func (s *chatService) messageAttachment(ctx context.Context, senderID uuid.UUID, messageType entities.MessageType, content string, mediaID *uuid.UUID) (*entities.Media, error) {
	switch messageType {
	case entities.MessageTypeText:
		if strings.TrimSpace(content) == "" {
			return nil, fmt.Errorf("%w: a text message needs content", ErrInvalidMessage)
		}
		if mediaID != nil {
			return nil, fmt.Errorf("%w: a text message cannot carry media", ErrInvalidMessage)
		}
		return nil, nil

	case entities.MessageTypeGif:
		// GIFs come from the GIF provider: the content is their URL.
		if !strings.HasPrefix(content, "https://") && !strings.HasPrefix(content, "http://") {
			return nil, fmt.Errorf("%w: a GIF message needs the GIF URL as content", ErrInvalidMessage)
		}
		if mediaID != nil {
			return nil, fmt.Errorf("%w: a GIF message cannot carry media", ErrInvalidMessage)
		}
		return nil, nil

	case entities.MessageTypeImage:
		if mediaID == nil {
			return nil, fmt.Errorf("%w: media_id is required for %s messages", ErrInvalidMessage, messageType)
		}
		if s.plans != nil && !isNilInterface(s.plans) {
			ok, _, err := s.plans.HasFeature(ctx, senderID, FeatureSendPhotos)
			if err != nil {
				return nil, err
			}
			if !ok {
				return nil, ErrPhotosNeedPlan
			}
		}
		if s.media == nil {
			return nil, ErrStorageNotConfigured
		}
		media, err := s.media.Attach(ctx, *mediaID, senderID, entities.MediaPurposeChatAttachment)
		if err != nil {
			return nil, err
		}
		if media.Kind != entities.MediaKindImage && media.Kind != entities.MediaKindGIF {
			return nil, fmt.Errorf("%w: media is a %s, not an image", ErrInvalidMessage, media.Kind)
		}
		return media, nil
	}
	return nil, fmt.Errorf("%w: unknown message type %q", ErrInvalidMessage, messageType)
}

// sender is the name and main photo URL a message shows for its sender;
// empty when they cannot be loaded (the message still goes out).
func (s *chatService) sender(userID uuid.UUID) (string, string) {
	u, err := s.userRepo.GetWithRelations(userID)
	if err != nil {
		chatLogger.Error("sender not loaded", "user_id", userID, "error", err)
		return "", ""
	}
	photo := ""
	if p := u.GetMainPhotoProfile(); p != nil && p.Media != nil {
		photo = s.media.MediaURL(p.Media)
	}
	return u.FullName, photo
}

func (s *chatService) mediaPayload(media *entities.Media) *wsmsg.MediaPayload {
	if media == nil {
		return nil
	}
	return &wsmsg.MediaPayload{
		ID:        media.ID,
		Kind:      string(media.Kind),
		MimeType:  media.MimeType,
		SizeBytes: media.SizeBytes,
		URL:       s.media.MediaURL(media),
		Width:     media.Width,
		Height:    media.Height,
	}
}

func (s *chatService) SendTypingEvent(ctx context.Context, userID, conversationID uuid.UUID, isTyping bool) error {
	participants, err := s.participantsFor(ctx, conversationID, userID)
	if err != nil {
		return err
	}

	if err := s.redisRepo.SetTyping(ctx, conversationID, userID, isTyping); err != nil {
		chatLogger.ErrorContext(ctx, "typing state not set", "error", err)
	}

	eventType := wsmsg.EventTypingStart
	if !isTyping {
		eventType = wsmsg.EventTypingStop
	}

	event := wsmsg.WSEvent{
		Type:           eventType,
		ConversationID: &conversationID,
		Payload: wsmsg.TypingPayload{
			ConversationID: conversationID,
			UserID:         userID,
		},
	}

	for _, participantID := range participants {
		if participantID != userID {
			s.deliver(ctx, participantID, event)
		}
	}

	return nil
}

func (s *chatService) SendReadReceipt(ctx context.Context, userID, conversationID, messageID uuid.UUID) error {
	participants, err := s.participantsFor(ctx, conversationID, userID)
	if err != nil {
		return err
	}

	if err := s.repo.MarkMessagesAsRead(ctx, conversationID, userID, messageID); err != nil {
		return err
	}

	if err := s.redisRepo.ResetUnreadCount(ctx, userID, conversationID); err != nil {
		chatLogger.ErrorContext(ctx, "unread count not reset", "error", err)
	}

	event := wsmsg.WSEvent{
		Type:           wsmsg.EventMessageRead,
		ConversationID: &conversationID,
		Payload: wsmsg.ReadPayload{
			ConversationID: conversationID,
			UserID:         userID,
			MessageID:      messageID,
		},
	}

	for _, participantID := range participants {
		if participantID != userID {
			s.deliver(ctx, participantID, event)
		}
	}

	return nil
}

func (s *chatService) GetConversations(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error) {
	convs, err := s.repo.GetUserConversations(ctx, userID, limit, cursor)
	if err != nil {
		return nil, err
	}
	return convs, s.attachBlocks(ctx, userID, convs)
}

// attachBlocks marks the conversations that a block has locked. They stay
// listed so the history can still be read.
func (s *chatService) attachBlocks(ctx context.Context, userID uuid.UUID, convs []entities.Conversation) error {
	ids := make([]uuid.UUID, len(convs))
	for i := range convs {
		ids[i] = convs[i].ID
	}
	status, err := s.repo.BlockStatus(ctx, userID, ids)
	if err != nil {
		return err
	}
	for i := range convs {
		convs[i].Block = status[convs[i].ID]
	}
	return nil
}

// NotifyBlockChange tells everyone in the conversations a block (or unblock)
// between userID and entityID affects, so open chats lock or unlock at once.
// Each participant gets their own view (only the blocker can unblock).
func (s *chatService) NotifyBlockChange(ctx context.Context, userID, entityID uuid.UUID) {
	ids, err := s.repo.ConversationsAffectedByBlock(ctx, userID, entityID)
	if err != nil {
		chatLogger.ErrorContext(ctx, "conversations affected by a block not found", "error", err)
		return
	}
	for _, convID := range ids {
		participants, err := s.repo.GetParticipantIDs(ctx, convID)
		if err != nil {
			chatLogger.ErrorContext(ctx, "participants not loaded", "conversation_id", convID, "error", err)
			continue
		}
		for _, p := range participants {
			status, err := s.repo.BlockStatus(ctx, p, []uuid.UUID{convID})
			if err != nil {
				chatLogger.ErrorContext(ctx, "block status not loaded", "conversation_id", convID, "participant_id", p, "error", err)
				continue
			}
			id := convID
			s.deliver(ctx, p, wsmsg.WSEvent{
				Type:           wsmsg.EventConversationBlock,
				ConversationID: &id,
				Payload: wsmsg.ConversationBlockPayload{
					ConversationID: convID,
					IsBlocked:      status[convID].Blocked,
					BlockedByMe:    status[convID].ByMe,
				},
			})
		}
	}
}

// requireEventChatOpen refuses messages in an event chat from someone who no
// longer takes part, or between people who blocked each other. A chat is open
// while the event runs; after it ends, only a matched pair's stays open.
func (s *chatService) requireEventChatOpen(ctx context.Context, senderID, conversationID uuid.UUID) error {
	st, err := s.repo.EventChatState(ctx, conversationID, senderID)
	if err != nil {
		return err
	}
	if !st.IsEvent {
		return nil
	}
	if st.Blocked {
		return ErrBlocked
	}
	open := st.Ongoing || (st.Ended && st.Matched)
	if !st.SenderIn || !open {
		return ErrEventChatClosed
	}
	return nil
}

// requireNotBlocked refuses new activity in a conversation locked by a block.
func (s *chatService) requireNotBlocked(ctx context.Context, userID, conversationID uuid.UUID) error {
	status, err := s.repo.BlockStatus(ctx, userID, []uuid.UUID{conversationID})
	if err != nil {
		return err
	}
	if status[conversationID].Blocked {
		return ErrBlocked
	}
	return nil
}

func (s *chatService) GetConversationByMatchID(ctx context.Context, userID, matchID uuid.UUID) (*entities.Conversation, error) {
	conv, err := s.repo.GetConversationByEntityID(ctx, matchID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && conv == nil) {
		return nil, ErrConversationNotFound
	}
	if err != nil {
		return nil, err
	}
	if err := s.requireParticipant(ctx, conv.ID, userID); err != nil {
		return nil, err
	}
	one := []entities.Conversation{*conv}
	if err := s.attachBlocks(ctx, userID, one); err != nil {
		return nil, err
	}
	conv.Block = one[0].Block
	return conv, nil
}

func (s *chatService) requireParticipant(ctx context.Context, conversationID, userID uuid.UUID) error {
	ok, err := s.repo.IsParticipant(ctx, conversationID, userID)
	if err != nil {
		return err
	}
	if !ok {
		return ErrNotConversationParticipant
	}
	return nil
}

func (s *chatService) GetNewMatches(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error) {
	convs, err := s.repo.GetNewMatches(ctx, userID, limit, cursor)
	if err != nil {
		return nil, err
	}
	return convs, s.attachBlocks(ctx, userID, convs)
}

func (s *chatService) GetUnreadCount(ctx context.Context, userID, conversationID uuid.UUID) (int, error) {
	count, err := s.redisRepo.GetUnreadCount(ctx, userID, conversationID)
	if err == nil && count > 0 {
		return count, nil
	}
	return s.repo.GetUnreadCount(ctx, conversationID, userID)
}

func (s *chatService) IsTyping(ctx context.Context, conversationID, userID uuid.UUID) (bool, error) {
	return s.redisRepo.IsTyping(ctx, conversationID, userID)
}

// MessagePageMax is the most messages a page holds.
const MessagePageMax = 100

func (s *chatService) GetMessages(ctx context.Context, userID, conversationID uuid.UUID, limit int, before *uuid.UUID) ([]entities.Message, error) {
	if err := s.requireParticipant(ctx, conversationID, userID); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > MessagePageMax {
		limit = MessagePageMax
	}
	return s.repo.GetConversationMessages(ctx, conversationID, limit, before)
}
