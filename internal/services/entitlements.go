package services

import (
	"errors"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// What users are given, by a promotion or a purchase. Each function works
// within the caller's transaction, so what is given and why are recorded
// together or not at all.

// SubscriptionGrant is a plan given to a user, and where it comes from.
type SubscriptionGrant struct {
	UserID uuid.UUID
	Plan   *entities.SubscriptionPlan
	// Days are added to a running subscription from when it ends, or start
	// now when none runs.
	Days int
	// Until, instead of Days, is when the subscription ends: the end of a
	// store's billing period. A running subscription that ends later is not
	// cut short.
	Until *time.Time

	Source      entities.SubscriptionSource
	PromotionID *uuid.UUID
	OrderID     *uuid.UUID

	// Replaces reports whether the running subscription is an earlier part of
	// the same one (a store subscription renewing or changing plan). It is then
	// replaced, plan and end as given, instead of added to.
	Replaces func(current *entities.UserSubscription) (bool, error)
	// Restart replaces the running subscription with this one, starting now
	// for Days: a paid upgrade, whose price already took the running one's
	// value off.
	Restart bool

	// StorePlatform is the store billing it, for a store subscription; Renews
	// whether that store renews it.
	StorePlatform *entities.Platform
	Renews        bool
	// Carry, for a store subscription bought while a plan not billed by a
	// store runs (a web pass, a promo, an admin grant), is how many days of
	// the new plan what is left of that one is worth. The store subscription
	// starts now on its plan, and those days run on after its period
	// (CarriedDays), so nothing either side paid for is lost.
	Carry func(current *entities.UserSubscription) (int, error)
}

// GrantSubscription gives a user a plan. A running subscription is extended
// and keeps whichever of the two plans ranks higher: a grant never moves a
// subscriber to a lower plan, and days of a lower plan are added at their
// worth in the higher one (PlanDays). It returns the new end and the plan the
// user now has.
func GrantSubscription(tx *gorm.DB, g SubscriptionGrant, now time.Time) (time.Time, string, error) {
	sub := entities.UserSubscription{UserID: g.UserID, PlanID: g.Plan.ID, StartedAt: now}
	planName := g.Plan.Name
	end := now.AddDate(0, 0, g.Days)
	if g.Until != nil {
		end = *g.Until
	}

	current, err := lockSubscription(tx, g.UserID)
	if err != nil {
		return time.Time{}, "", err
	}
	sub.StorePlatform, sub.Renews = g.StorePlatform, g.Renews
	sub.Source, sub.PromotionID, sub.OrderID = g.Source, g.PromotionID, g.OrderID
	if current != nil && runs(current, now) && !g.Restart {
		replace := false
		if g.Replaces != nil {
			if replace, err = g.Replaces(current); err != nil {
				return time.Time{}, "", err
			}
		}
		sub.StartedAt = current.StartedAt
		switch {
		case replace:
			// The same store subscription renewing or changing plan: its
			// carried days still run on after the new period.
			sub.CarriedDays = current.CarriedDays
			end = end.AddDate(0, 0, current.CarriedDays)
		case g.StorePlatform != nil && current.StorePlatform == nil && g.Carry != nil:
			carry, err := g.Carry(current)
			if err != nil {
				return time.Time{}, "", err
			}
			sub.StartedAt, sub.CarriedDays = now, carry
			end = end.AddDate(0, 0, carry)
		default:
			days := g.Days
			if current.Plan != nil && current.Plan.Rank > g.Plan.Rank {
				sub.PlanID, planName = current.PlanID, current.Plan.Name
				// Days of a lower plan count for what they are worth.
				if g.Until == nil {
					if days, err = PlanDays(tx, g.Plan.ID, current.PlanID, g.Days); err != nil {
						return time.Time{}, "", err
					}
				}
			}
			if g.Until == nil {
				end = current.ExpiredAt.AddDate(0, 0, days)
			} else if current.ExpiredAt.After(end) {
				end = current.ExpiredAt
			}
			sub.CarriedDays = current.CarriedDays
			// Days added to a store subscription keep it the store's, and
			// run on after its period.
			if g.StorePlatform == nil {
				sub.StorePlatform, sub.Renews = current.StorePlatform, current.Renews
				if current.StorePlatform != nil {
					// It stays the store's subscription, so its renewals
					// still find it.
					sub.CarriedDays += days
					sub.Source, sub.PromotionID, sub.OrderID = current.Source, current.PromotionID, current.OrderID
				}
			}
		}
	}

	sub.ExpiredAt = end
	sub.IsActive = true
	if err := tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{
			"plan_id", "started_at", "expired_at", "is_active", "source", "promotion_id", "order_id",
			"store_platform", "renews", "carried_days", "deleted_at", "updated_at",
		}),
	}).Create(&sub).Error; err != nil {
		return time.Time{}, "", err
	}
	return sub.ExpiredAt, planName, nil
}

// EndSubscription ends the user's running subscription now, when belongs says
// it is the one to end. It reports whether it ended one. Days it carries
// (CarriedDays: what was left of the plan a store subscription replaced, or
// days bought on the web) still run, from now, no longer billed by a store.
func EndSubscription(tx *gorm.DB, userID uuid.UUID, now time.Time, belongs func(*entities.UserSubscription) (bool, error)) (bool, error) {
	current, err := lockSubscription(tx, userID)
	if err != nil || current == nil || !runs(current, now) {
		return false, err
	}
	ok, err := belongs(current)
	if err != nil || !ok {
		return false, err
	}
	return true, tx.Model(current).UpdateColumns(map[string]any{
		"expired_at": now.AddDate(0, 0, current.CarriedDays), "carried_days": 0,
		"store_platform": nil, "renews": false, "updated_at": now,
	}).Error
}

// SetRenewal records whether the store renews the user's running
// subscription, when belongs says it is the one. It reports whether it set it.
func SetRenewal(tx *gorm.DB, userID uuid.UUID, now time.Time, renews bool, belongs func(*entities.UserSubscription) (bool, error)) (bool, error) {
	current, err := lockSubscription(tx, userID)
	if err != nil || current == nil || !runs(current, now) {
		return false, err
	}
	ok, err := belongs(current)
	if err != nil || !ok {
		return false, err
	}
	return true, tx.Model(current).UpdateColumns(map[string]any{"renews": renews, "updated_at": now}).Error
}

// ShortenSubscription takes days off the end of the user's running
// subscription: what a refunded pass gave. It ends now at the earliest.
func ShortenSubscription(tx *gorm.DB, userID uuid.UUID, days int, now time.Time) error {
	current, err := lockSubscription(tx, userID)
	if err != nil || current == nil || !runs(current, now) {
		return err
	}
	end := current.ExpiredAt.AddDate(0, 0, -days)
	if end.Before(now) {
		end = now
	}
	// Days carried past a store period are the first to go: a renewal
	// would otherwise give them back.
	return tx.Model(current).UpdateColumns(map[string]any{
		"expired_at": end, "carried_days": max(0, current.CarriedDays-days), "updated_at": now,
	}).Error
}

// WorthDays is how many days of a plan an amount is worth, by the price per
// day of its monthly web product (rounded to the nearest day). It is 0 when
// the plan has no such price.
func WorthDays(tx *gorm.DB, plan uuid.UUID, worth float64) (int, error) {
	rate, err := planDayPrice(tx, plan)
	if err != nil || rate <= 0 {
		return 0, err
	}
	return int(math.Round(worth / rate)), nil
}

// PlanDays converts days of one plan into days of another of the same worth,
// by the price per day of each plan's monthly web product (rounded down). It
// returns the days unchanged when either price is missing.
func PlanDays(tx *gorm.DB, from, to uuid.UUID, days int) (int, error) {
	fromRate, err := planDayPrice(tx, from)
	if err != nil {
		return 0, err
	}
	toRate, err := planDayPrice(tx, to)
	if err != nil {
		return 0, err
	}
	if fromRate <= 0 || toRate <= 0 {
		return days, nil
	}
	return int(float64(days) * fromRate / toRate), nil
}

// planDayPrice is a plan's price per day: its monthly web product's price
// over its days (0 when there is none).
func planDayPrice(tx *gorm.DB, planID uuid.UUID) (float64, error) {
	var products []entities.Product
	err := tx.Where("plan_id = ? AND kind = ? AND days = 30", planID, entities.ProductSubscription).
		Order("is_active DESC, price").Limit(1).Find(&products).Error
	if err != nil || len(products) == 0 || products[0].Days == nil || *products[0].Days <= 0 {
		return 0, err
	}
	return products[0].Price / float64(*products[0].Days), nil
}

// lockSubscription loads the user's subscription row (one per user, deleted
// or not) for update; nil when there is none.
func lockSubscription(tx *gorm.DB, userID uuid.UUID) (*entities.UserSubscription, error) {
	var current entities.UserSubscription
	err := tx.Unscoped().Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: clause.CurrentTable}}).
		Preload("Plan").Where("user_id = ?", userID).First(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &current, nil
}

func runs(s *entities.UserSubscription, now time.Time) bool {
	return s.IsActive && (s.DeletedAt == nil || !s.DeletedAt.Valid) && s.ExpiredAt.After(now)
}

// GrantConsumable adds amount of an item to the user's balance.
func GrantConsumable(tx *gorm.DB, userID uuid.UUID, itemType string, amount int) error {
	row := entities.UserConsumable{UserID: userID, ItemType: itemType, Amount: amount}
	return tx.Clauses(clause.OnConflict{
		Columns: []clause.Column{{Name: "user_id"}, {Name: "item_type"}},
		DoUpdates: clause.Assignments(map[string]any{
			"amount":     gorm.Expr("user_consumables.amount + ?", amount),
			"updated_at": time.Now(),
		}),
	}).Create(&row).Error
}

// RevokeConsumable takes amount of an item back from the user's balance, as
// much of it as is left: what was already used stays used.
func RevokeConsumable(tx *gorm.DB, userID uuid.UUID, itemType string, amount int) error {
	return tx.Model(&entities.UserConsumable{}).Where("user_id = ? AND item_type = ?", userID, itemType).
		UpdateColumns(map[string]any{"amount": gorm.Expr("GREATEST(amount - ?, 0)", amount), "updated_at": time.Now()}).Error
}
