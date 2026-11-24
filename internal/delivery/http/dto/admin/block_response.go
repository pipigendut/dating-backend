package admindto

import (
	"time"

	"github.com/google/uuid"
)

// UserBlocksResponse is who a user blocked and who blocked them.
type UserBlocksResponse struct {
	Blocked   []BlockedItem `json:"blocked"`
	BlockedBy []BlockerItem `json:"blocked_by"`
}

// BlockedItem is a user or group the user blocked.
type BlockedItem struct {
	EntityID   uuid.UUID  `json:"entity_id"`
	EntityType string     `json:"entity_type" enums:"user,group"`
	UserID     *uuid.UUID `json:"user_id,omitempty"`
	Name       string     `json:"name"`
	CreatedAt  time.Time  `json:"created_at"`
}

// BlockerItem is someone who blocked the user, or a group they are in.
type BlockerItem struct {
	UserID    uuid.UUID `json:"user_id"`
	Name      string    `json:"name"`
	GroupName string    `json:"group_name,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}
