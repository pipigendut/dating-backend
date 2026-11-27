package dtov1

import (
	"time"

	"github.com/google/uuid"
)

// ActiveStatusRequest switches whether the people the user chats with see
// when they are active. Off also hides everyone else's from the user.
type ActiveStatusRequest struct {
	ShowActive *bool `json:"show_active" binding:"required"`
}

type ActiveStatusResponse struct {
	ShowActive bool `json:"show_active"`
}

// PresenceResponse is the other person's activity in a direct chat. It is
// left out when either of them hides their activity, or a block locks the
// chat.
type PresenceResponse struct {
	UserID       uuid.UUID `json:"user_id"`
	Online       bool      `json:"online"`
	LastActiveAt time.Time `json:"last_active_at"`
}
