package dtov1

import "time"

type RedeemCodeRequest struct {
	Code string `json:"code" binding:"required,max=64"`
}

// RedeemCodeResponse is what a code gave.
type RedeemCodeResponse struct {
	Promotion   string          `json:"promotion"`
	Description string          `json:"description"`
	Rewards     []GrantedReward `json:"rewards"`
}

// GrantedReward is one thing given: days of a plan (until when it now runs),
// or an amount of boosts or crushes.
type GrantedReward struct {
	Kind     string     `json:"kind" enums:"subscription,consumable"`
	Plan     string     `json:"plan,omitempty"`
	Days     int        `json:"days,omitempty"`
	Until    *time.Time `json:"until,omitempty"`
	ItemType string     `json:"item_type,omitempty" enums:"boost,crush"`
	Amount   int        `json:"amount,omitempty"`
}
