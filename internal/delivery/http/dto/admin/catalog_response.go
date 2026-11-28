package admindto

import (
	"time"

	"github.com/google/uuid"
)

type UserSubscriptionItem struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	PlanName  string    `json:"plan_name"`
	StartedAt time.Time `json:"started_at"`
	ExpiredAt time.Time `json:"expired_at"`
	IsActive  bool      `json:"is_active"`
}

type ProductResponse struct {
	ID              uuid.UUID  `json:"id"`
	Code            string     `json:"code"`
	Name            string     `json:"name"`
	Kind            string     `json:"kind" enums:"subscription,consumable"`
	PlanID          *uuid.UUID `json:"plan_id"`
	PlanName        string     `json:"plan_name,omitempty"`
	Days            *int       `json:"days"`
	ItemType        *string    `json:"item_type"`
	Amount          *int       `json:"amount"`
	Price           float64    `json:"price"`
	Currency        string     `json:"currency"`
	AppleProductID  *string    `json:"apple_product_id"`
	GoogleProductID *string    `json:"google_product_id"`
	IsActive        bool       `json:"is_active"`
	SortOrder       int        `json:"sort_order"`
	CreatedAt       time.Time  `json:"created_at"`
	UpdatedAt       time.Time  `json:"updated_at"`
}
