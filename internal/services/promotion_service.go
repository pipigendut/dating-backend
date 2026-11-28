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
			until, plan, err := GrantSubscription(tx, SubscriptionGrant{
				UserID: userID, Plan: r.Plan, Days: *r.Days, Source: entities.SubscriptionPromo, PromotionID: &promo.ID,
			}, now)
			if err != nil {
				return nil, err
			}
			granted = append(granted, entities.GrantedReward{Kind: r.Kind, Plan: plan, Days: *r.Days, Until: &until})
		case entities.RewardConsumable:
			if err := GrantConsumable(tx, userID, *r.ItemType, *r.Amount); err != nil {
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
