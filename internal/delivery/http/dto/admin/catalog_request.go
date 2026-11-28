package admindto

import "github.com/google/uuid"

type FeatureRequest struct {
	FeatureKey   string `json:"feature_key" binding:"required"`
	DisplayTitle string `json:"display_title"`
	Category     string `json:"category"`
	Icon         string `json:"icon"`
	IsConsumable bool   `json:"is_consumable"`
	Amount       int    `json:"amount"`
	IsActive     bool   `json:"is_active"`
}

type SavePlanRequest struct {
	Name     string `json:"name" binding:"required"`
	IsActive bool   `json:"is_active"`
	// Rank orders the plans by tier, higher is more (Plus 1, Premium 2, Ultimate 3).
	Rank     int              `json:"rank" binding:"min=0,max=100"`
	Features []FeatureRequest `json:"features"`
}

// SaveProductRequest is a subscription product {kind: "subscription",
// plan_id, days} or a consumable one {kind: "consumable", item_type, amount}.
// The store product IDs tie it to the App Store and Google Play; empty when
// it is not sold there.
type SaveProductRequest struct {
	Code            string     `json:"code" binding:"required" example:"premium_1m"`
	Name            string     `json:"name" binding:"required" example:"Premium, 1 month"`
	Kind            string     `json:"kind" binding:"required" enums:"subscription,consumable"`
	PlanID          *uuid.UUID `json:"plan_id"`
	Days            int        `json:"days" example:"30"`
	ItemType        string     `json:"item_type" enums:"boost,crush"`
	Amount          int        `json:"amount"`
	Price           float64    `json:"price" example:"20000"`
	Currency        string     `json:"currency" example:"IDR"`
	AppleProductID  string     `json:"apple_product_id"`
	GoogleProductID string     `json:"google_product_id"`
	IsActive        bool       `json:"is_active"`
	SortOrder       int        `json:"sort_order"`
}
