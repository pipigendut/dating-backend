package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

type ChatRepository interface {
	// BlockStatus reports, for each conversation, whether its two sides are
	// blocked and whether userID made the block.
	// PurgeEndedConversations deletes for good, with their messages, up to
	// limit chats that ended (an unmatch or a disbanded group) before the
	// given time, and returns how many it deleted.
	// EventChatState describes an event chat for a sender (IsEvent false for
	// any other chat).
	EventChatState(ctx context.Context, conversationID, senderID uuid.UUID) (EventChatState, error)
	PurgeEndedConversations(ctx context.Context, endedBefore time.Time, limit int) (int64, error)
	// PurgeDeletedMessages deletes for good up to limit messages that were
	// hidden (soft-deleted, e.g. those of a deleted account in a group chat)
	// before the given time, and returns how many it deleted.
	PurgeDeletedMessages(ctx context.Context, deletedBefore time.Time, limit int) (int64, error)
	BlockStatus(ctx context.Context, userID uuid.UUID, conversationIDs []uuid.UUID) (map[uuid.UUID]entities.ConversationBlock, error)
	// ConversationsAffectedByBlock returns the conversations whose lock can
	// change when userID blocks or unblocks entityID: between the user (or a
	// group they are in) and the entity (or, for a user, a group they are in).
	ConversationsAffectedByBlock(ctx context.Context, userID, entityID uuid.UUID) ([]uuid.UUID, error)

	// Conversations
	CreateConversation(ctx context.Context, conversation *entities.Conversation) error
	GetNewMatches(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error)
	GetConversationByID(ctx context.Context, id uuid.UUID) (*entities.Conversation, error)
	GetUserConversations(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error)
	GetConversationBetweenUsers(ctx context.Context, user1ID, user2ID uuid.UUID) (*entities.Conversation, error)
	GetConversationByEntityID(ctx context.Context, entityID uuid.UUID) (*entities.Conversation, error)
	GetUnreadCount(ctx context.Context, conversationID, userID uuid.UUID) (int, error)
	IsParticipant(ctx context.Context, conversationID, userID uuid.UUID) (bool, error)
	// GetParticipantIDs returns the user IDs in a conversation, and nothing
	// else. It is what high-frequency events (typing, read receipts) need.
	GetParticipantIDs(ctx context.Context, conversationID uuid.UUID) ([]uuid.UUID, error)

	// Messages
	CreateMessage(ctx context.Context, message *entities.Message) error
	// GetConversationMessages is a page of a conversation's messages, newest
	// first: the latest, or those sent before the message before (by time,
	// then id), so new messages arriving never shift a page.
	GetConversationMessages(ctx context.Context, conversationID uuid.UUID, limit int, before *uuid.UUID) ([]entities.Message, error)
	MarkMessagesAsRead(ctx context.Context, conversationID, userID uuid.UUID, messageID uuid.UUID) error
	UpdateConversationLastMessage(ctx context.Context, conversationID, messageID uuid.UUID, sentAt time.Time) error
}

// EventChatState is whether someone may write in an event chat.
type EventChatState struct {
	IsEvent  bool
	Ongoing  bool // the event is running
	SenderIn bool // the sender still takes part
	Blocked  bool // the two sides blocked each other
	Ended    bool // the event has ended
	Matched  bool // the pair matched in the event
}
