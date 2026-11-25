package entities

import (
	"time"

	"github.com/google/uuid"
)

type ConversationType string

const (
	ConversationTypeDirect ConversationType = "direct"
	ConversationTypeGroup  ConversationType = "group"
	// ConversationTypeEvent is the chat of an event match: kept out of the
	// app's own chat lists, read-only once the event is over.
	ConversationTypeEvent ConversationType = "event"
)

type Conversation struct {
	SoftDeleteModel
	Type          ConversationType `gorm:"type:varchar(20);default:'direct';index" json:"type"`
	EntityID      *uuid.UUID       `gorm:"type:uuid;index" json:"entity_id"` // Associated entity (match)
	Match         *Match           `gorm:"foreignKey:EntityID" json:"match,omitempty"`
	LastMessageID *uuid.UUID       `gorm:"type:uuid;index" json:"last_message_id"`
	LastMessageAt time.Time        `gorm:"index" json:"last_message_at"`
	VisibleAt     time.Time        `gorm:"index" json:"visible_at"` // When this conversation becomes visible

	// The two sides of the match, recorded when an unmatch ends the chat
	// (DeletedAt). The messages are kept for EndedChatRetention as report
	// evidence, then purged.
	EndedEntity1ID *uuid.UUID `gorm:"type:uuid" json:"-"`
	EndedEntity2ID *uuid.UUID `gorm:"type:uuid" json:"-"`

	// Set on an event match's chat (Type event).
	EventID      *uuid.UUID `gorm:"type:uuid" json:"-"`
	EventMatchID *uuid.UUID `gorm:"type:uuid" json:"-"`

	Participants []ConversationParticipant `gorm:"foreignKey:ConversationID" json:"participants,omitempty"`
	Messages     []Message                 `gorm:"foreignKey:ConversationID" json:"messages,omitempty"`

	// Not stored: filled in by the chat service for the requesting user.
	Block ConversationBlock `gorm:"-" json:"-"`
}

// ConversationBlock is whether a conversation is locked by a block.
type ConversationBlock struct {
	// Blocked: the two sides blocked each other; no new messages.
	Blocked bool
	// ByMe: the requesting user made the block, so they can lift it.
	ByMe bool
}

// EndedChatRetention is how long the messages of a chat ended by an unmatch
// are kept, so the other person can still report what was said.
const EndedChatRetention = 30 * 24 * time.Hour

type ConversationParticipant struct {
	BaseModel
	ConversationID    uuid.UUID  `gorm:"type:uuid;uniqueIndex:idx_conv_user;index;not null"`
	UserID            uuid.UUID  `gorm:"type:uuid;uniqueIndex:idx_conv_user;index;not null"`
	LastReadMessageID *uuid.UUID `gorm:"type:uuid;index"` // Optimization for read receipts

	// Associations
	User     *User         `gorm:"foreignKey:UserID"`
	Presence *UserPresence `gorm:"foreignKey:UserID"`
}

type MessageType string

const (
	MessageTypeText  MessageType = "text"
	MessageTypeImage MessageType = "image"
	MessageTypeGif   MessageType = "gif"
	MessageTypeVideo MessageType = "video"
)

type MessageStatus string

const (
	MessageStatusSent      MessageStatus = "sent"
	MessageStatusDelivered MessageStatus = "delivered"
	MessageStatusRead      MessageStatus = "read"
)

type Message struct {
	SoftDeleteModel
	ConversationID uuid.UUID     `gorm:"type:uuid;index:idx_conv_created;index;not null"`
	SenderID       uuid.UUID     `gorm:"type:uuid;index;not null"`
	Type           MessageType   `gorm:"type:varchar(20);not null"`
	Status         MessageStatus `gorm:"type:varchar(20);default:'sent';index"`
	Content        string        `gorm:"type:text"` // For text messages or URLs
	ReplyToID      *uuid.UUID    `gorm:"type:uuid;index"`

	Metadata MessageMetadata `gorm:"serializer:json;type:jsonb"`

	// MediaID is the uploaded attachment of an image or video message.
	MediaID *uuid.UUID `gorm:"type:uuid;index"`

	// Associations
	Sender *User  `gorm:"foreignKey:SenderID"`
	Media  *Media `gorm:"foreignKey:MediaID"`
}

type MessageMetadata struct {
	GifProvider string `json:"gif_provider,omitempty"`
	ImageWidth  int    `json:"image_width,omitempty"`
	ImageHeight int    `json:"image_height,omitempty"`
}

type MessageRead struct {
	BaseModel
	MessageID      uuid.UUID `gorm:"type:uuid;index;not null"`
	UserID         uuid.UUID `gorm:"type:uuid;index;not null"`
	ConversationID uuid.UUID `gorm:"type:uuid;index;not null"`
}

type UserPresence struct {
	BaseModel
	UserID     uuid.UUID `gorm:"primaryKey;type:uuid"`
	IsOnline   bool      `gorm:"index"`
	LastSeenAt time.Time `gorm:"index"`
}
