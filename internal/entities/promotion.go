package entities

import (
	"time"

	"github.com/google/uuid"
)

// PromotionTrigger is how a promotion is claimed.
type PromotionTrigger string

const (
	// PromotionTriggerCode: the user types one of the promotion's codes.
	PromotionTriggerCode PromotionTrigger = "code"
	// PromotionTriggerRegistration: given on registration, no code.
	PromotionTriggerRegistration PromotionTrigger = "registration"
)

// Promotion is something given away (its rewards) and the terms: when it
// runs, and how many times it can be claimed in total and per user (nil:
// no limit).
type Promotion struct {
	BaseModel
	Name        string           `gorm:"not null"`
	Description string           `gorm:"not null;default:''"`
	Trigger     PromotionTrigger `gorm:"type:varchar(20);not null"`
	StartsAt    *time.Time
	EndsAt      *time.Time
	IsActive    bool `gorm:"not null;default:true"`
	MaxTotal    *int
	MaxPerUser  *int

	Rewards []PromotionReward `gorm:"foreignKey:PromotionID"`
	Codes   []PromoCode       `gorm:"foreignKey:PromotionID"`
}

// RunsAt reports whether the promotion can be claimed at t.
func (p *Promotion) RunsAt(t time.Time) bool {
	return p.IsActive && (p.StartsAt == nil || !t.Before(*p.StartsAt)) && (p.EndsAt == nil || t.Before(*p.EndsAt))
}

// RewardKind is what a reward gives.
type RewardKind string

const (
	// RewardSubscription: days of a plan.
	RewardSubscription RewardKind = "subscription"
	// RewardConsumable: an amount of boosts or crushes.
	RewardConsumable RewardKind = "consumable"
)

// PromotionReward is one thing a promotion gives: Days of Plan, or Amount
// of ItemType.
type PromotionReward struct {
	BaseModel
	PromotionID uuid.UUID  `gorm:"type:uuid;not null;index"`
	Kind        RewardKind `gorm:"type:varchar(20);not null"`
	PlanID      *uuid.UUID `gorm:"type:uuid"`
	Days        *int
	ItemType    *string `gorm:"type:varchar(20)"`
	Amount      *int

	Plan *SubscriptionPlan `gorm:"foreignKey:PlanID"`
}

// PromoCode is a code that claims a promotion, with its own limit (nil: none
// beyond the promotion's). Codes are stored upper case.
type PromoCode struct {
	BaseModel
	PromotionID    uuid.UUID `gorm:"type:uuid;not null;index"`
	Code           string    `gorm:"type:varchar(64);not null;uniqueIndex"`
	MaxRedemptions *int
	IsActive       bool `gorm:"not null;default:true"`
}

// PromotionRedemption is one claim of a promotion by a user, with what they
// were given at the time.
type PromotionRedemption struct {
	BaseModel
	PromotionID uuid.UUID       `gorm:"type:uuid;not null"`
	PromoCodeID *uuid.UUID      `gorm:"type:uuid"`
	UserID      uuid.UUID       `gorm:"type:uuid;not null"`
	Rewards     []GrantedReward `gorm:"serializer:json;type:jsonb;not null"`
}

// GrantedReward is what one reward actually gave a user.
type GrantedReward struct {
	Kind RewardKind `json:"kind"`
	// A subscription: the plan, the days added, and until when it now runs.
	Plan  string     `json:"plan,omitempty"`
	Days  int        `json:"days,omitempty"`
	Until *time.Time `json:"until,omitempty"`
	// A consumable: how many of which item.
	ItemType string `json:"item_type,omitempty"`
	Amount   int    `json:"amount,omitempty"`
}
