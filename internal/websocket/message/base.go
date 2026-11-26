package message

import "github.com/google/uuid"

// EventType defines the type of WebSocket event
type EventType string

const (
	EventUserOnline  EventType = "USER_ONLINE"
	EventUserOffline EventType = "USER_OFFLINE"
	EventError       EventType = "ERROR"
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
}
