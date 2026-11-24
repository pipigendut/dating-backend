package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	wshub "github.com/pipigendut/dating-backend/internal/websocket/hub"
	wsmsg "github.com/pipigendut/dating-backend/internal/websocket/message"
	"gorm.io/gorm"
)

type ChatService interface {
	SendMessage(ctx context.Context, senderID, conversationID uuid.UUID, messageType entities.MessageType, content string, metadata *entities.MessageMetadata, mediaID *uuid.UUID) error
	SendTypingEvent(ctx context.Context, userID, conversationID uuid.UUID, isTyping bool) error
	SendReadReceipt(ctx context.Context, userID, conversationID, messageID uuid.UUID) error

	// Queries
	GetConversations(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error)
	GetNewMatches(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error)
	GetUnreadCount(ctx context.Context, userID, conversationID uuid.UUID) (int, error)
	IsTyping(ctx context.Context, conversationID, userID uuid.UUID) (bool, error)
	GetMessages(ctx context.Context, userID, conversationID uuid.UUID, limit, offset int) ([]entities.Message, error)
	GetConversationByMatchID(ctx context.Context, userID, matchID uuid.UUID) (*entities.Conversation, error)
}

// chatMedia is what the chat needs from the media service: claiming an
// uploaded attachment for a message and resolving its URL.
type chatMedia interface {
	Attach(ctx context.Context, mediaID uuid.UUID, ownerID uuid.UUID, purpose entities.MediaPurpose) (*entities.Media, error)
	MediaURL(media *entities.Media) string
}

type chatService struct {
	media     chatMedia
	repo      repository.ChatRepository
	userRepo  repository.UserRepository
	swipeRepo repository.SwipeRepository
	redisRepo repository.RedisRepository
	notifySvc NotificationService
	hub       *wshub.Hub
}

func NewChatService(repo repository.ChatRepository, userRepo repository.UserRepository, swipeRepo repository.SwipeRepository, redisRepo repository.RedisRepository, notifySvc NotificationService, hub *wshub.Hub, media chatMedia) ChatService {
	return &chatService{
		media:     media,
		repo:      repo,
		userRepo:  userRepo,
		swipeRepo: swipeRepo,
		redisRepo: redisRepo,
		notifySvc: notifySvc,
		hub:       hub,
	}
}

// conversationFor loads a conversation and verifies that userID is one of its
// participants. Every action on a conversation goes through it.
func (s *chatService) conversationFor(ctx context.Context, conversationID, userID uuid.UUID) (*entities.Conversation, error) {
	conv, err := s.repo.GetConversationByID(ctx, conversationID)
	if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && conv == nil) {
		return nil, ErrConversationNotFound
	}
	if err != nil {
		return nil, err
	}
	for _, p := range conv.Participants {
		if p.UserID == userID {
			return conv, nil
		}
	}
	return nil, ErrNotConversationParticipant
}

func (s *chatService) SendMessage(ctx context.Context, senderID, conversationID uuid.UUID, messageType entities.MessageType, content string, metadata *entities.MessageMetadata, mediaID *uuid.UUID) error {
	conv, err := s.conversationFor(ctx, conversationID, senderID)
	if err != nil {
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
		log.Printf("[ChatService] Failed to update conversation last message: %v", err)
	}

	// 3. Redis: Increment unread count for todos participants except sender
	for _, p := range conv.Participants {
		if p.UserID != senderID {
			if _, err := s.redisRepo.IncrementUnreadCount(ctx, p.UserID, conversationID); err != nil {
				log.Printf("[ChatService] Failed to increment unread count: %v", err)
			}
		}
	}

	// 4. Broadcast to Hub (Real-time)
	event := wsmsg.WSEvent{
		Type:           wsmsg.EventReceiveMessage,
		ConversationID: &conversationID,
		Payload: wsmsg.MessagePayload{
			ID:             msg.ID,
			ConversationID: conversationID,
			SenderID:       senderID,
			Content:        content,
			Type:           string(messageType),
			CreatedAt:      msg.CreatedAt.Format(time.RFC3339),
			Media:          s.mediaPayload(media),
		},
	}

	for _, p := range conv.Participants {
		// Broadcast to everyone (including sender for tab syncing)
		s.publishChatEvent(ctx, p.UserID, event)
		s.hub.BroadcastEvent(event, p.UserID)
	}

	// 5. Push Notification (Debounced)
	if err := s.notifySvc.TriggerChatNotification(ctx, conversationID, msg.ID); err != nil {
		log.Printf("[ChatService] Failed to trigger notification: %v", err)
	}

	return nil
}

// messageAttachment validates a message's shape for its type and, for image
// and video messages, claims the uploaded media for the sender. It returns nil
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

	case entities.MessageTypeImage, entities.MessageTypeVideo:
		if mediaID == nil {
			return nil, fmt.Errorf("%w: media_id is required for %s messages", ErrInvalidMessage, messageType)
		}
		if s.media == nil {
			return nil, ErrStorageNotConfigured
		}
		media, err := s.media.Attach(ctx, *mediaID, senderID, entities.MediaPurposeChatAttachment)
		if err != nil {
			return nil, err
		}
		isVideo := media.Kind == entities.MediaKindVideo
		if (messageType == entities.MessageTypeVideo) != isVideo {
			return nil, fmt.Errorf("%w: media is a %s, not a %s", ErrInvalidMessage, media.Kind, messageType)
		}
		return media, nil
	}
	return nil, fmt.Errorf("%w: unknown message type %q", ErrInvalidMessage, messageType)
}

func (s *chatService) mediaPayload(media *entities.Media) *wsmsg.MediaPayload {
	if media == nil {
		return nil
	}
	return &wsmsg.MediaPayload{
		ID:         media.ID,
		Kind:       string(media.Kind),
		MimeType:   media.MimeType,
		SizeBytes:  media.SizeBytes,
		URL:        s.media.MediaURL(media),
		Width:      media.Width,
		Height:     media.Height,
		DurationMs: media.DurationMs,
	}
}

// publishChatEvent fans an event out to other instances via Redis. Delivery is
// best-effort: a publish failure is logged and does not fail the caller.
func (s *chatService) publishChatEvent(ctx context.Context, targetUserID uuid.UUID, event wsmsg.WSEvent) {
	err := s.redisRepo.PublishEvent(ctx, "chat:events", struct {
		TargetUserID uuid.UUID     `json:"target_user_id"`
		Event        wsmsg.WSEvent `json:"event"`
	}{
		TargetUserID: targetUserID,
		Event:        event,
	})
	if err != nil {
		log.Printf("[ChatService] Failed to publish chat event: %v", err)
	}
}

func (s *chatService) SendTypingEvent(ctx context.Context, userID, conversationID uuid.UUID, isTyping bool) error {
	conv, err := s.conversationFor(ctx, conversationID, userID)
	if err != nil {
		return err
	}

	if err := s.redisRepo.SetTyping(ctx, conversationID, userID, isTyping); err != nil {
		log.Printf("[ChatService] Failed to set typing state: %v", err)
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

	for _, p := range conv.Participants {
		if p.UserID != userID {
			s.publishChatEvent(ctx, p.UserID, event)
			s.hub.BroadcastEvent(event, p.UserID)
		}
	}

	return nil
}

func (s *chatService) SendReadReceipt(ctx context.Context, userID, conversationID, messageID uuid.UUID) error {
	conv, err := s.conversationFor(ctx, conversationID, userID)
	if err != nil {
		return err
	}

	if err := s.repo.MarkMessagesAsRead(ctx, conversationID, userID, messageID); err != nil {
		return err
	}

	if err := s.redisRepo.ResetUnreadCount(ctx, userID, conversationID); err != nil {
		log.Printf("[ChatService] Failed to reset unread count: %v", err)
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

	for _, p := range conv.Participants {
		if p.UserID != userID {
			s.publishChatEvent(ctx, p.UserID, event)
			s.hub.BroadcastEvent(event, p.UserID)
		}
	}

	return nil
}

func (s *chatService) GetConversations(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error) {
	return s.repo.GetUserConversations(ctx, userID, limit, cursor)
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
	return s.repo.GetNewMatches(ctx, userID, limit, cursor)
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

func (s *chatService) GetMessages(ctx context.Context, userID, conversationID uuid.UUID, limit, offset int) ([]entities.Message, error) {
	if err := s.requireParticipant(ctx, conversationID, userID); err != nil {
		return nil, err
	}
	return s.repo.GetConversationMessages(ctx, conversationID, limit, offset)
}
