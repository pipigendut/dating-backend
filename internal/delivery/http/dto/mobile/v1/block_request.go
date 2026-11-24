package dtov1

import "github.com/google/uuid"

// BlockRequest blocks a user or a group, by its entity ID.
type BlockRequest struct {
	EntityID uuid.UUID `json:"entity_id" binding:"required"`
}
