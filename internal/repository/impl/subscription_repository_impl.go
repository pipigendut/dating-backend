package impl

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

type subscriptionRepository struct {
	db *gorm.DB
}

func NewSubscriptionRepository(db *gorm.DB) repository.SubscriptionRepository {
	return &subscriptionRepository{db: db}
}

func (r *subscriptionRepository) Order(ctx context.Context, id uuid.UUID) (*entities.Order, error) {
	var order entities.Order
	err := r.db.WithContext(ctx).First(&order, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &order, err
}

func (r *subscriptionRepository) GetActiveSubscription(ctx context.Context, userID uuid.UUID) (*entities.UserSubscription, error) {
	var sub entities.UserSubscription
	err := r.db.WithContext(ctx).
		Preload("Plan").
		Preload("Plan.Features").
		Where("user_id = ? AND is_active = true AND expired_at > ?", userID, time.Now()).
		First(&sub).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil
		}
		return nil, err
	}
	return &sub, nil
}

func (r *subscriptionRepository) GetPlanFeatures(ctx context.Context, planID uuid.UUID) ([]entities.SubscriptionPlanFeature, error) {
	var features []entities.SubscriptionPlanFeature
	err := r.db.WithContext(ctx).
		Where("plan_id = ?", planID).
		Find(&features).Error
	return features, err
}

func (r *subscriptionRepository) GetConsumables(ctx context.Context, userID uuid.UUID) ([]entities.UserConsumable, error) {
	var consumables []entities.UserConsumable
	err := r.db.WithContext(ctx).
		Where("user_id = ? AND amount > 0", userID).
		Find(&consumables).Error
	return consumables, err
}

func (r *subscriptionRepository) UseConsumable(ctx context.Context, userID uuid.UUID, itemType string) (bool, error) {
	// One statement, so two uses at once cannot both take the last one.
	res := r.db.WithContext(ctx).Model(&entities.UserConsumable{}).
		Where("user_id = ? AND item_type = ? AND amount > 0", userID, itemType).
		Updates(map[string]any{"amount": gorm.Expr("amount - 1"), "last_used_at": time.Now()})
	return res.RowsAffected == 1, res.Error
}

func (r *subscriptionRepository) CreateEntityBoost(ctx context.Context, boost *entities.EntityBoost) error {
	return r.db.WithContext(ctx).Create(boost).Error
}

func (r *subscriptionRepository) GetActiveBoost(ctx context.Context, entityID uuid.UUID) (*entities.EntityBoost, error) {
	var boost entities.EntityBoost
	now := time.Now()
	err := r.db.WithContext(ctx).
		Where("entity_id = ? AND started_at <= ? AND expires_at > ?", entityID, now, now).
		First(&boost).Error

	if err != nil {
		if err == gorm.ErrRecordNotFound {
			return nil, nil // No active boost
		}
		return nil, err
	}
	return &boost, nil
}

func (r *subscriptionRepository) ActiveProducts(ctx context.Context) ([]entities.Product, error) {
	var products []entities.Product
	err := r.db.WithContext(ctx).
		Preload("Plan.Features", "is_active").
		Joins("LEFT JOIN subscription_plans sp ON sp.id = products.plan_id").
		Where("products.is_active AND (products.plan_id IS NULL OR sp.is_active)").
		Order("products.sort_order, products.price, products.code").
		Find(&products).Error
	return products, err
}
