package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// PromotionRepository stores promotions, their rewards and codes, for the
// dashboard. The app claims promotions through services.PromotionService.
type PromotionRepository interface {
	// List returns promotions, newest first, with their counts.
	List(ctx context.Context, page Page) ([]PromotionRow, int64, error)
	// Get returns a promotion with its rewards (and their plans) and its
	// codes, newest first, or gorm.ErrRecordNotFound.
	Get(ctx context.Context, id uuid.UUID) (*entities.Promotion, error)
	CountRedemptions(ctx context.Context, promotionID uuid.UUID) (int64, error)
	// CodeRedemptionCounts returns how often each code of the promotion was
	// redeemed; codes never redeemed are left out.
	CodeRedemptionCounts(ctx context.Context, promotionID uuid.UUID) (map[uuid.UUID]int64, error)
	// Create stores a promotion with its rewards.
	Create(ctx context.Context, promotion *entities.Promotion) error
	// Update saves the promotion's fields and replaces its rewards.
	Update(ctx context.Context, promotion *entities.Promotion) error

	// ExistingCodes returns which of codes are already taken.
	ExistingCodes(ctx context.Context, codes []string) ([]string, error)
	// CreateCodes stores codes, all or none.
	CreateCodes(ctx context.Context, codes []entities.PromoCode) error
	GetCode(ctx context.Context, id uuid.UUID) (*entities.PromoCode, error)
	// UpdateCode saves a code's is_active and max_redemptions.
	UpdateCode(ctx context.Context, code *entities.PromoCode) error

	// ListRedemptions returns the claims of a promotion, newest first.
	ListRedemptions(ctx context.Context, promotionID uuid.UUID, page Page) ([]PromotionRedemptionRow, int64, error)
}

// PromotionRow is a promotion in the list, with its counts.
type PromotionRow struct {
	entities.Promotion
	RedemptionCount int64
	CodeCount       int64
}

// PromotionRedemptionRow is one claim with who made it and the code used.
type PromotionRedemptionRow struct {
	ID       uuid.UUID
	UserID   uuid.UUID
	UserName string
	// Code is nil for a registration promotion.
	Code      *string
	Rewards   []entities.GrantedReward `gorm:"serializer:json"`
	CreatedAt time.Time
}
