package message

import (
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

const (
	EventSendMessage    EventType = "SEND_MESSAGE"
	EventReceiveMessage EventType = "RECEIVE_MESSAGE"
	EventTypingStart    EventType = "TYPING_START"
	EventTypingStop     EventType = "TYPING_STOP"
	EventMessageRead    EventType = "MESSAGE_READ"
	// EventConversationBlock tells a participant that a block locked or
	// unlocked a conversation (server → client).
	EventConversationBlock EventType = "CONVERSATION_BLOCK"
)

// ConversationBlockPayload is the payload for CONVERSATION_BLOCK events. It is
// computed per recipient: BlockedByMe is true only for whoever made the block.
type ConversationBlockPayload struct {
	ConversationID uuid.UUID `json:"conversation_id"`
	IsBlocked      bool      `json:"is_blocked"`
	BlockedByMe    bool      `json:"blocked_by_me"`
}

// SendMessagePayload is the payload for SEND_MESSAGE events (client → server)
type SendMessagePayload struct {
	Content     string `json:"content"`
	MessageType string `json:"message_type"`
	// MediaID is the uploaded attachment for image and video messages.
	MediaID *uuid.UUID `json:"media_id,omitempty"`
}

// MessagePayload is the payload for RECEIVE_MESSAGE events (server → client)
type MessagePayload struct {
	ID             uuid.UUID `json:"id"`
	ConversationID uuid.UUID `json:"conversation_id"`
	SenderID       uuid.UUID `json:"sender_id"`
	// SenderName and SenderPhotoURL let a group chat show who wrote it at
	// once, as the message list does.
	SenderName     string `json:"sender_name,omitempty"`
	SenderPhotoURL string `json:"sender_photo_url,omitempty"`
	Content        string `json:"content"`
	Type           string `json:"type"`
	// Metadata is the message's extra data (a GIF's size, ...), as in the
	// message list.
	Metadata  entities.MessageMetadata `json:"metadata"`
	CreatedAt string                   `json:"created_at"`
	// Media is the attachment of an image or video message.
	Media *MediaPayload `json:"media,omitempty"`
}

// MediaPayload describes a message attachment. URL may be a short-lived signed URL.
type MediaPayload struct {
	ID         uuid.UUID `json:"id"`
	Kind       string    `json:"kind"`
	MimeType   string    `json:"mime_type"`
	SizeBytes  int64     `json:"size_bytes"`
	URL        string    `json:"url"`
	Width      *int      `json:"width,omitempty"`
	Height     *int      `json:"height,omitempty"`
	DurationMs *int      `json:"duration_ms,omitempty"`
}

// TypingPayload is the payload for TYPING_START / TYPING_STOP events
type TypingPayload struct {
	ConversationID uuid.UUID `json:"conversation_id"`
	UserID         uuid.UUID `json:"user_id"`
}

// ReadPayload is the payload for MESSAGE_READ events
type ReadPayload struct {
	ConversationID uuid.UUID `json:"conversation_id"`
	MessageID      uuid.UUID `json:"message_id"`
	UserID         uuid.UUID `json:"user_id"`
}
