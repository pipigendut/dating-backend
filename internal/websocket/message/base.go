package message

import (
	"time"

	"github.com/google/uuid"
)

// EventType defines the type of WebSocket event
type EventType string

const (
	// EventPresence: someone the recipient chats with came online, went
	// offline, or stopped showing their activity.
	EventPresence EventType = "PRESENCE"
	EventError    EventType = "ERROR"
)

// WSEvent is the top-level envelope for all WebSocket messages
type WSEvent struct {
	Type           EventType   `json:"type"`
	ConversationID *uuid.UUID  `json:"conversation_id,omitempty"`
	Payload        interface{} `json:"payload"`
}

// ErrorPayload is the payload for ERROR events: a request the client sent
// over the socket was refused.
type ErrorPayload struct {
	Message string `json:"message"`
	Code    int    `json:"code,omitempty"`
	// Reason is a machine-readable cause, e.g. "blocked" when the
	// conversation is locked by a block.
	Reason string `json:"reason,omitempty"`
	// Request is the event type that failed, e.g. SEND_MESSAGE.
	Request EventType `json:"request,omitempty"`
	// RetryAfter is in seconds, with reason "rate_limited".
	RetryAfter int `json:"retry_after,omitempty"`
	// UUID is the failed request's uuid in the server's logs (the app shows
	// its start as an error code for a failure on the server's side).
	UUID string `json:"uuid,omitempty"`
}

// PresencePayload is the payload for PRESENCE events. Online false with no
// LastActiveAt means the user no longer shows their activity.
type PresencePayload struct {
	UserID       uuid.UUID  `json:"user_id"`
	Online       bool       `json:"online"`
	LastActiveAt *time.Time `json:"last_active_at"`
}
