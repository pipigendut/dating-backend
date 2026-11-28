package dtov1

import "github.com/google/uuid"

// CatalogResponse is what is for sale: plans, each with the products selling
// it for a number of days, and boosts and crushes.
type CatalogResponse struct {
	Plans       []PlanOffer   `json:"plans"`
	Consumables []ProductItem `json:"consumables"`
}

// PlanOffer is a plan, what it gives, and how it is sold.
type PlanOffer struct {
	ID       uuid.UUID     `json:"id"`
	Name     string        `json:"name" example:"Premium"`
	Rank     int           `json:"rank"`
	Features []PlanFeature `json:"features"`
	Products []ProductItem `json:"products"`
}

type PlanFeature struct {
	FeatureKey   string `json:"feature_key" example:"see_likes"`
	DisplayTitle string `json:"display_title"`
	Category     string `json:"category"`
	Icon         string `json:"icon"`
	IsConsumable bool   `json:"is_consumable"`
	Amount       int    `json:"amount"`
}

// ProductItem is a product: days of a plan, or an amount of boosts or
// crushes. The store product IDs are what to buy with the store SDK, when it
// is sold in that store; on the web it is paid as an order.
type ProductItem struct {
	Code            string  `json:"code" example:"premium_1m"`
	Name            string  `json:"name" example:"Premium, 1 month"`
	Kind            string  `json:"kind" enums:"subscription,consumable"`
	Days            *int    `json:"days,omitempty" example:"30"`
	ItemType        *string `json:"item_type,omitempty" enums:"boost,crush"`
	Amount          *int    `json:"amount,omitempty"`
	Price           float64 `json:"price" example:"20000"`
	Currency        string  `json:"currency" example:"IDR"`
	AppleProductID  *string `json:"apple_product_id,omitempty"`
	GoogleProductID *string `json:"google_product_id,omitempty"`
}
