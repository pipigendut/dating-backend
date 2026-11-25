package dtov1

import "github.com/google/uuid"

// ReportRequest reports a user or a group to the moderators.
type ReportRequest struct {
	EntityID uuid.UUID `json:"entity_id" binding:"required"`
	// Reason is one of: fake_profile, inappropriate_content, harassment, scam,
	// underage, other. "other" needs details.
	Reason  string `json:"reason" binding:"required"`
	Details string `json:"details"`
	// ConversationID is set when reporting from a chat; the last messages are
	// kept as evidence.
	ConversationID *uuid.UUID `json:"conversation_id"`
	// AlsoBlock blocks the reported user or group as well.
	AlsoBlock bool `json:"also_block"`
	// EventID is set when reporting from inside an event.
	EventID *uuid.UUID `json:"event_id"`
}
