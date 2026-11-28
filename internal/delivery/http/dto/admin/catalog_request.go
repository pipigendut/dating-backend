package admindto

type PriceRequest struct {
	DurationType string  `json:"duration_type" binding:"required" example:"monthly"`
	Price        float64 `json:"price"`
	Currency     string  `json:"currency" example:"USD"`
	ExternalSlug string  `json:"external_slug" binding:"required"`
}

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
	Prices   []PriceRequest   `json:"prices"`
	Features []FeatureRequest `json:"features"`
}

type SavePackageRequest struct {
	Name     string  `json:"name" binding:"required"`
	ItemType string  `json:"item_type" binding:"required"`
	Amount   int     `json:"amount" binding:"required"`
	Price    float64 `json:"price"`
	IsActive bool    `json:"is_active"`
}
