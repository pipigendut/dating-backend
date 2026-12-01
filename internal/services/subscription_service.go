package services

import (
	"context"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
)

type SubscriptionService interface {
	GetActiveSubscription(ctx context.Context, userID uuid.UUID) (*entities.UserSubscription, error)
	HasFeature(ctx context.Context, userID uuid.UUID, featureKey string) (bool, interface{}, error)
	GetConsumables(ctx context.Context, userID uuid.UUID) (map[string]int, error)
	UseConsumable(ctx context.Context, userID uuid.UUID, consumableType string) (bool, error)
	IsBoosted(ctx context.Context, entityID uuid.UUID) (bool, *time.Time, error)
	// BoostStatus is IsBoosted for an entity the user may act as.
	BoostStatus(ctx context.Context, userID, entityID uuid.UUID) (bool, *time.Time, error)
	// GetProducts is what the app offers for sale.
	GetProducts(ctx context.Context) ([]entities.Product, error)
	GetStatus(ctx context.Context, userID uuid.UUID) (*MonetizationStatus, error)
	ActivateBoost(ctx context.Context, userID, entityID uuid.UUID) (*entities.EntityBoost, error)
}

type MonetizationStatus struct {
	IsPremium   bool            `json:"is_premium"`
	PlanName    string          `json:"plan_name"`
	Features    map[string]bool `json:"features"`
	Consumables map[string]int  `json:"consumables"`
	// Subscription is the running one, nil without.
	Subscription *SubscriptionInfo `json:"subscription,omitempty"`
}

// SubscriptionInfo tells the user until when their plan runs and whether
// it renews: shown on their profile and under Settings → Subscription.
type SubscriptionInfo struct {
	PlanName  string    `json:"plan_name"`
	PlanRank  int       `json:"plan_rank"`
	StartedAt time.Time `json:"started_at"`
	EndsAt    time.Time `json:"ends_at"`
	// Source: paid, promo or admin.
	Source string `json:"source"`
	// Store is the store billing it (ios: App Store, android: Google Play),
	// absent for a web pass, a promotion or an admin grant; Renews whether
	// that store renews it on EndsAt.
	Store  string `json:"store,omitempty"`
	Renews bool   `json:"renews"`
	// PeriodDays is the length of what was bought (30, 365), when paid: an
	// upgrade is to the same length.
	PeriodDays int `json:"period_days,omitempty"`
	// Product is the product bought, when paid; BoughtOn where (web, ios,
	// android).
	Product  string `json:"product,omitempty"`
	BoughtOn string `json:"bought_on,omitempty"`
	// CarriedDays run on after a store subscription's billing period: what
	// was left of the plan it replaced, and days bought on the web. For a
	// store subscription, PeriodEndsAt is when that period ends (and it
	// renews, when Renews); EndsAt is that plus the carried days.
	CarriedDays  int        `json:"carried_days,omitempty"`
	PeriodEndsAt *time.Time `json:"period_ends_at,omitempty"`
}

type subscriptionService struct {
	repo      repository.SubscriptionRepository
	userRepo  repository.UserRepository
	redisRepo repository.RedisRepository
	configSvc ConfigService
	entities  repository.EntityRepository
}

func NewSubscriptionService(
	repo repository.SubscriptionRepository,
	userRepo repository.UserRepository,
	redisRepo repository.RedisRepository,
	configSvc ConfigService,
	entityRepo repository.EntityRepository,
) SubscriptionService {
	return &subscriptionService{
		repo:      repo,
		userRepo:  userRepo,
		redisRepo: redisRepo,
		configSvc: configSvc,
		entities:  entityRepo,
	}
}

func (s *subscriptionService) GetActiveSubscription(ctx context.Context, userID uuid.UUID) (*entities.UserSubscription, error) {
	return s.repo.GetActiveSubscription(ctx, userID)
}

func (s *subscriptionService) HasFeature(ctx context.Context, userID uuid.UUID, featureKey string) (bool, interface{}, error) {
	sub, err := s.GetActiveSubscription(ctx, userID)
	if err != nil {
		return false, nil, err
	}
	if sub == nil || sub.Plan == nil {
		return false, nil, nil
	}

	for _, f := range sub.Plan.Features {
		if f.FeatureKey == featureKey {
			return f.IsActive, f.IsActive, nil
		}
	}

	return false, nil, nil
}

func (s *subscriptionService) GetConsumables(ctx context.Context, userID uuid.UUID) (map[string]int, error) {
	counts := map[string]int{
		"boost": 0,
		"crush": 0,
	}

	consumables, err := s.repo.GetConsumables(ctx, userID)
	if err != nil {
		return counts, err
	}

	for _, cons := range consumables {
		counts[cons.ItemType] += cons.Amount
	}

	return counts, nil
}

func (s *subscriptionService) UseConsumable(ctx context.Context, userID uuid.UUID, consumableType string) (bool, error) {
	return s.repo.UseConsumable(ctx, userID, consumableType)
}

func (s *subscriptionService) IsBoosted(ctx context.Context, entityID uuid.UUID) (bool, *time.Time, error) {
	boost, err := s.repo.GetActiveBoost(ctx, entityID)
	if err != nil {
		return false, nil, err
	}

	if boost == nil {
		return false, nil, nil
	}

	if s.redisRepo != nil {
		_ = s.redisRepo.SetUserBoost(ctx, entityID, boost.ExpiresAt)
	}

	return true, &boost.ExpiresAt, nil
}

func (s *subscriptionService) GetProducts(ctx context.Context) ([]entities.Product, error) {
	return s.repo.ActiveProducts(ctx)
}

func (s *subscriptionService) GetStatus(ctx context.Context, userID uuid.UUID) (*MonetizationStatus, error) {
	sub, err := s.repo.GetActiveSubscription(ctx, userID)
	if err != nil {
		return nil, err
	}

	consumables, err := s.GetConsumables(ctx, userID)
	if err != nil {
		return nil, err
	}

	status := &MonetizationStatus{
		IsPremium:   false,
		PlanName:    "Free",
		Features:    make(map[string]bool),
		Consumables: consumables,
	}

	if sub != nil && sub.Plan != nil {
		status.IsPremium = true
		status.PlanName = sub.Plan.Name
		for _, f := range sub.Plan.Features {
			status.Features[f.FeatureKey] = f.IsActive
		}
		info := &SubscriptionInfo{
			PlanName: sub.Plan.Name, PlanRank: sub.Plan.Rank, StartedAt: sub.StartedAt, EndsAt: sub.ExpiredAt,
			Source: string(sub.Source), Renews: sub.Renews,
		}
		if sub.StorePlatform != nil {
			info.Store = string(*sub.StorePlatform)
			info.CarriedDays = sub.CarriedDays
			periodEnd := sub.ExpiredAt.AddDate(0, 0, -sub.CarriedDays)
			info.PeriodEndsAt = &periodEnd
		}
		if sub.OrderID != nil {
			order, err := s.repo.Order(ctx, *sub.OrderID)
			if err != nil {
				return nil, err
			}
			if order != nil {
				info.PeriodDays, info.Product, info.BoughtOn = order.Product.Days, order.Product.Code, string(order.Platform)
			}
		}
		status.Subscription = info
	}

	return status, nil
}

// requireEntityOwner verifies that userID may act as entityID. The entity ID
// comes from the client, so it must never be trusted on its own.
func (s *subscriptionService) requireEntityOwner(ctx context.Context, userID, entityID uuid.UUID) error {
	owned, err := s.entities.IsOwnedBy(ctx, entityID, userID)
	if err != nil {
		return err
	}
	if !owned {
		return ErrNotEntityOwner
	}
	return nil
}

func (s *subscriptionService) BoostStatus(ctx context.Context, userID, entityID uuid.UUID) (bool, *time.Time, error) {
	if err := s.requireEntityOwner(ctx, userID, entityID); err != nil {
		return false, nil, err
	}
	return s.IsBoosted(ctx, entityID)
}

func (s *subscriptionService) ActivateBoost(ctx context.Context, userID, entityID uuid.UUID) (*entities.EntityBoost, error) {
	if err := s.requireEntityOwner(ctx, userID, entityID); err != nil {
		return nil, err
	}

	active, err := s.repo.GetActiveBoost(ctx, entityID)
	if err != nil {
		return nil, err
	}
	if active != nil {
		return nil, fmt.Errorf("this entity already has an active boost until %s", active.ExpiresAt.Format(time.Kitchen))
	}

	success, err := s.UseConsumable(ctx, userID, "boost")
	if err != nil {
		return nil, err
	}
	if !success {
		return nil, fmt.Errorf("insufficient boost balance")
	}

	durationMinutes := s.configSvc.Int("boost_duration_minutes")

	now := time.Now()
	expiresAt := now.Add(time.Duration(durationMinutes) * time.Minute)

	boost := &entities.EntityBoost{
		EntityID:  entityID,
		StartedAt: now,
		ExpiresAt: expiresAt,
	}

	if err := s.repo.CreateEntityBoost(ctx, boost); err != nil {
		return nil, err
	}

	if s.redisRepo != nil {
		_ = s.redisRepo.SetUserBoost(ctx, entityID, boost.ExpiresAt)
	}

	return boost, nil
}
