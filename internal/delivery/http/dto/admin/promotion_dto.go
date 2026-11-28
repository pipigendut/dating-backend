package admindto

import (
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// PromotionRewardRequest is {kind: "subscription", plan_id, days} or
// {kind: "consumable", item_type: "boost"|"crush", amount}.
type PromotionRewardRequest struct {
	Kind     string     `json:"kind" enums:"subscription,consumable"`
	PlanID   *uuid.UUID `json:"plan_id"`
	Days     int        `json:"days"`
	ItemType string     `json:"item_type" enums:"boost,crush"`
	Amount   int        `json:"amount"`
}

// SavePromotionRequest creates or edits a promotion. The trigger cannot
// change after creation. A null limit is no limit. The rewards are replaced
// as a whole.
type SavePromotionRequest struct {
	Name        string                   `json:"name"`
	Description string                   `json:"description"`
	Trigger     string                   `json:"trigger" enums:"code,registration"`
	StartsAt    *time.Time               `json:"starts_at"`
	EndsAt      *time.Time               `json:"ends_at"`
	IsActive    bool                     `json:"is_active"`
	MaxTotal    *int                     `json:"max_total"`
	MaxPerUser  *int                     `json:"max_per_user"`
	Rewards     []PromotionRewardRequest `json:"rewards"`
}

// CreatePromoCodesRequest is either one custom code ({code}), or a count of
// codes to generate: prefix followed by length random characters.
type CreatePromoCodesRequest struct {
	Code           string `json:"code" example:"SUMMER25"`
	Count          int    `json:"count" example:"100"`
	Length         int    `json:"length" example:"8"`
	Prefix         string `json:"prefix" example:"SUMMER-"`
	MaxRedemptions *int   `json:"max_redemptions"`
}

// UpdatePromoCodeRequest sets both fields; a null max_redemptions is no
// limit of the code's own.
type UpdatePromoCodeRequest struct {
	IsActive       *bool `json:"is_active" binding:"required"`
	MaxRedemptions *int  `json:"max_redemptions"`
}

type PromotionResponse struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Description string     `json:"description"`
	Trigger     string     `json:"trigger"`
	StartsAt    *time.Time `json:"starts_at"`
	EndsAt      *time.Time `json:"ends_at"`
	IsActive    bool       `json:"is_active"`
	MaxTotal    *int       `json:"max_total"`
	MaxPerUser  *int       `json:"max_per_user"`
	// Status is derived: paused (not active), scheduled, running or ended.
	Status          string    `json:"status" enums:"paused,scheduled,running,ended"`
	RedemptionCount int64     `json:"redemption_count"`
	CodeCount       int64     `json:"code_count"`
	CreatedAt       time.Time `json:"created_at"`
}

type PromotionRewardResponse struct {
	Kind     string     `json:"kind"`
	PlanID   *uuid.UUID `json:"plan_id,omitempty"`
	PlanName string     `json:"plan_name,omitempty"`
	Days     *int       `json:"days,omitempty"`
	ItemType *string    `json:"item_type,omitempty"`
	Amount   *int       `json:"amount,omitempty"`
}

type PromoCodeResponse struct {
	ID              uuid.UUID `json:"id"`
	Code            string    `json:"code"`
	MaxRedemptions  *int      `json:"max_redemptions"`
	IsActive        bool      `json:"is_active"`
	RedemptionCount int64     `json:"redemption_count"`
	CreatedAt       time.Time `json:"created_at"`
}

type PromotionDetailResponse struct {
	PromotionResponse
	Rewards []PromotionRewardResponse `json:"rewards"`
	Codes   []PromoCodeResponse       `json:"codes"`
}

type PromotionRedemptionResponse struct {
	ID       uuid.UUID `json:"id"`
	UserID   uuid.UUID `json:"user_id"`
	UserName string    `json:"user_name"`
	Code     *string   `json:"code"`
	// Rewards is what the user was given at the time.
	Rewards   []entities.GrantedReward `json:"rewards"`
	CreatedAt time.Time                `json:"created_at"`
}
