package dtov1

import "github.com/google/uuid"

type ActivateBoostRequest struct {
	EntityID uuid.UUID `json:"entity_id" binding:"required"`
}
