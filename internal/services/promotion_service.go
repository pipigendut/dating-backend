package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Why a code can't be redeemed. The messages are shown to the user; none
// tells a code that never existed from one that ended.
var (
	ErrPromoCodeInvalid     = errors.New("this code isn't valid or has expired")
	ErrPromoUsedUp          = errors.New("this code has been used up")
	ErrPromoAlreadyRedeemed = errors.New("you've already used this code")
)

// PromotionService gives promotions to users: by a code they type, or on
// registration.
type PromotionService interface {
	// Redeem claims the promotion behind code for the user, giving its
	// rewards; it returns what was given, and the promotion.
	Redeem(ctx context.Context, userID uuid.UUID, code string) (*entities.PromotionRedemption, *entities.Promotion, error)
	// GrantRegistration gives a new user the registration promotions that run.
	GrantRegistration(ctx context.Context, userID uuid.UUID)
}

type promotionService struct {
	db  *gorm.DB
	now func() time.Time
}

func NewPromotionService(db *gorm.DB) PromotionService {
	return &promotionService{db: db, now: time.Now}
}

// NormalizeCode is how codes are stored and matched: upper case, no spaces.
func NormalizeCode(code string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return unicode.ToUpper(r)
	}, code)
}

func (s *promotionService) Redeem(ctx context.Context, userID uuid.UUID, code string) (*entities.PromotionRedemption, *entities.Promotion, error) {
	code = NormalizeCode(code)
	if len(code) < 4 || len(code) > 64 {
		return nil, nil, ErrPromoCodeInvalid
	}
	var redemption *entities.PromotionRedemption
	var promo *entities.Promotion
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Locking the code, then its promotion, makes claims of one promotion
		// take turns, so the limits hold under concurrent redemptions.
		var pc entities.PromoCode
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("code = ?", code).First(&pc).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrPromoCodeInvalid
			}
			return err
		}
		var err error
		promo, err = lockPromotion(tx, pc.PromotionID)
		if err != nil {
			return err
		}
		if !pc.IsActive || promo.Trigger != entities.PromotionTriggerCode || !promo.RunsAt(s.now()) {
			return ErrPromoCodeInvalid
		}
		redemption, err = s.claim(tx, promo, &pc, userID)
		return err
	})
	if err != nil {
		return nil, nil, err
	}
	return redemption, promo, nil
}

func (s *promotionService) GrantRegistration(ctx context.Context, userID uuid.UUID) {
	var ids []uuid.UUID
	if err := s.db.WithContext(ctx).Model(&entities.Promotion{}).
		Where("trigger = ? AND is_active", entities.PromotionTriggerRegistration).
		Pluck("id", &ids).Error; err != nil {
		log.Printf("[Promotion] registration promotions for %s: %v", userID, err)
		return
	}
	for _, id := range ids {
		err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			promo, err := lockPromotion(tx, id)
			if err != nil {
				return err
			}
			if !promo.RunsAt(s.now()) {
				return nil
			}
			_, err = s.claim(tx, promo, nil, userID)
			return err
		})
		if err != nil && !errors.Is(err, ErrPromoUsedUp) && !errors.Is(err, ErrPromoAlreadyRedeemed) {
			log.Printf("[Promotion] registration promotion %s for %s: %v", id, userID, err)
		}
	}
}

func lockPromotion(tx *gorm.DB, id uuid.UUID) (*entities.Promotion, error) {
	var promo entities.Promotion
	err := tx.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: clause.CurrentTable}}).
		Preload("Rewards.Plan").First(&promo, "id = ?", id).Error
	return &promo, err
}

// claim checks the limits and gives the promotion's rewards, all within tx:
// either every reward is given and the claim recorded, or nothing is.
func (s *promotionService) claim(tx *gorm.DB, promo *entities.Promotion, code *entities.PromoCode, userID uuid.UUID) (*entities.PromotionRedemption, error) {
	count := func(where string, args ...any) (int, error) {
		var n int64
		err := tx.Model(&entities.PromotionRedemption{}).Where(where, args...).Count(&n).Error
		return int(n), err
	}
	if promo.MaxTotal != nil {
		n, err := count("promotion_id = ?", promo.ID)
		if err != nil {
			return nil, err
		}
		if n >= *promo.MaxTotal {
			return nil, ErrPromoUsedUp
		}
	}
	if code != nil && code.MaxRedemptions != nil {
		n, err := count("promo_code_id = ?", code.ID)
		if err != nil {
			return nil, err
		}
		if n >= *code.MaxRedemptions {
			return nil, ErrPromoUsedUp
		}
	}
	// Registration promotions are for registering, once.
	perUser := promo.MaxPerUser
	if promo.Trigger == entities.PromotionTriggerRegistration {
		once := 1
		perUser = &once
	}
	if perUser != nil {
		n, err := count("promotion_id = ? AND user_id = ?", promo.ID, userID)
		if err != nil {
			return nil, err
		}
		if n >= *perUser {
			return nil, ErrPromoAlreadyRedeemed
		}
	}

	now := s.now()
	granted := make([]entities.GrantedReward, 0, len(promo.Rewards))
	for _, r := range promo.Rewards {
		switch r.Kind {
		case entities.RewardSubscription:
			until, plan, err := grantPromoSubscription(tx, userID, r.Plan, *r.Days, promo.ID, now)
			if err != nil {
				return nil, err
			}
			granted = append(granted, entities.GrantedReward{Kind: r.Kind, Plan: plan, Days: *r.Days, Until: &until})
		case entities.RewardConsumable:
			if err := grantConsumable(tx, userID, *r.ItemType, *r.Amount); err != nil {
				return nil, err
			}
			granted = append(granted, entities.GrantedReward{Kind: r.Kind, ItemType: *r.ItemType, Amount: *r.Amount})
		default:
			return nil, fmt.Errorf("promotion %s has a reward of unknown kind %q", promo.ID, r.Kind)
		}
	}

	redemption := &entities.PromotionRedemption{PromotionID: promo.ID, UserID: userID, Rewards: granted}
	if code != nil {
		redemption.PromoCodeID = &code.ID
	}
	if err := tx.Create(redemption).Error; err != nil {
		return nil, err
	}
	return redemption, nil
}

// grantPromoSubscription adds days of plan to the user's subscription. A
// running subscription is extended from when it ends, and keeps whichever of
// the two plans ranks higher; otherwise the days start now. It returns the new
// end and the plan the user now has.
func grantPromoSubscription(tx *gorm.DB, userID uuid.UUID, plan *entities.SubscriptionPlan, days int, promotionID uuid.UUID, now time.Time) (time.Time, string, error) {
	sub := entities.UserSubscription{UserID: userID, PlanID: plan.ID, StartedAt: now}
	from, planName := now, plan.Name

	// One row per user, deleted or not.
	var current entities.UserSubscription
	err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: clause.CurrentTable}}).
		Preload("Plan").Where("user_id = ?", userID).First(&current).Error
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
	case err != nil:
		return time.Time{}, "", err
	case current.IsActive && (current.DeletedAt == nil || !current.DeletedAt.Valid) && current.ExpiredAt.After(now):
		from, sub.StartedAt = current.ExpiredAt, current.StartedAt
		if current.Plan != nil && current.Plan.Rank > plan.Rank {
			sub.PlanID, planName = current.PlanID, current.Plan.Name
		}
	}

	sub.ExpiredAt = from.AddDate(0, 0, days)
	sub.IsActive = true
	sub.Source = entities.SubscriptionPromo
	sub.PromotionID = &promotionID
	if err := tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"plan_id", "started_at", "expired_at", "is_active", "source", "promotion_id", "deleted_at", "updated_at",
		}),
	}).Create(&sub).Error; err != nil {
		return time.Time{}, "", err
	}
	if err := tx.Model(&entities.User{}).Where("id = ?", userID).UpdateColumn("is_premium", true).Error; err != nil {
		return time.Time{}, "", err
	}
	return sub.ExpiredAt, planName, nil
}

// grantConsumable adds amount of an item to the user's balance.
func grantConsumable(tx *gorm.DB, userID uuid.UUID, itemType string, amount int) error {
	row := entities.UserConsumable{UserID: userID, ItemType: itemType, Amount: amount}
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}, {Name: "item_type"}},
		DoUpdates: clause.Assignments(map[string]any{
			"amount":     gorm.Expr("user_consumables.amount + ?", amount),
			"updated_at": time.Now(),
		}),
	}).Create(&row).Error
}
