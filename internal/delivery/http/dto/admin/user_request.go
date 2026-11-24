package admindto

import (
	"github.com/google/uuid"
)

type BanRequest struct {
	Reason string `json:"reason" binding:"required"`
}

type GrantSubscriptionRequest struct {
	PlanID uuid.UUID `json:"plan_id" binding:"required"`
	Days   int       `json:"days" binding:"required"`
}

type GrantConsumableRequest struct {
	ItemType string `json:"item_type" binding:"required" example:"boost"`
	Amount   int    `json:"amount" binding:"required"`
}
