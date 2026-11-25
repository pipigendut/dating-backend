package dtov1

import (
	"time"

	"github.com/google/uuid"
)

// EndedChatResponse is someone the user chatted with in a chat that ended
// (an unmatch, or their account was deleted) in the last 30 days.
type EndedChatResponse struct {
	EntityID uuid.UUID `json:"entity_id"`
	Type     string    `json:"type"` // user or group
	Name     string    `json:"name"`
	PhotoURL string    `json:"photo_url,omitempty"`
	// AccountDeleted: they deleted their account.
	AccountDeleted bool      `json:"account_deleted"`
	EndedAt        time.Time `json:"ended_at"`
	// Reported: you already reported them since the chat ended.
	Reported bool `json:"reported"`
}
