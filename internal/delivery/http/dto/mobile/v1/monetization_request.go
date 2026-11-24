package dtov1

import "github.com/google/uuid"

type PurchaseRequest struct {
	ItemID  string `json:"item_id"`
	PlanID  string `json:"plan_id"`
	PriceID string `json:"price_id"`
}

type ActivateBoostRequest struct {
	EntityID uuid.UUID `json:"entity_id" binding:"required"`
}
