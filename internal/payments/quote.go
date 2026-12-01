package payments

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
	"gorm.io/gorm"
)

// What a web purchase of a subscription does to the one running, and what
// it costs. The rules keep it fair both ways and shown before paying:
//
//   - The same plan extends it: the days are added after it ends.
//   - A higher plan is an upgrade: it starts now, for the product's days, and
//     the running one's remaining worth is taken off the price. When that
//     worth is the whole price or more, nothing is paid and it is converted
//     into days of the higher plan instead, so none of it is lost. An upgrade
//     is to the same length (a 1-year pass to a 1-year plan). From a plan
//     given for free (a promotion, an admin) nothing comes off the price,
//     but its remaining days are added at their worth in the higher plan.
//   - A lower plan cannot be bought while a higher one runs.
//   - Nothing can be bought on the web while a store subscription that
//     renews runs (it would be billed twice); with renewal off it can only
//     be extended there, and upgraded in the app it came from.
//
// In the apps the store sells, so none of this applies: a store subscription
// bought while a plan not billed by a store runs starts now, and what is
// left of that plan runs on after its period (CarriedDays).

// QuoteKind is what a purchase does.
type QuoteKind string

const (
	QuoteNew     QuoteKind = "new"     // nothing runs: it starts now
	QuoteExtend  QuoteKind = "extend"  // the same plan: days added after the running one ends
	QuoteUpgrade QuoteKind = "upgrade" // a higher plan: starts now, the running one's worth off the price
)

// Quote is what buying a product costs the user now, and what they get.
type Quote struct {
	Product *entities.Product
	Kind    QuoteKind
	// Price is the product's price; Credit the running subscription's
	// remaining worth taken off it; Pay what is left to pay.
	Price, Credit, Pay float64
	// Days is how long the plan bought runs; Until when the user's plan ends
	// after buying.
	Days  int
	Until time.Time
	// Converted: the credit covered the whole price and was turned into
	// days (Days is then more than the product's).
	Converted bool
	// Current is the running subscription, if any; CreditOrderID the order
	// the credit comes from.
	Current       *entities.UserSubscription
	CreditOrderID *uuid.UUID
	// CarriedDays, for a store purchase: the days of the new plan what is
	// left of the running one (not billed by a store) is kept as.
	CarriedDays int
}

// Errors of a purchase that the running subscription rules out.
var (
	ErrStoreRenews    = errors.New("your subscription renews through the app store: change or cancel it there, so you are not billed twice")
	ErrStoreUpgrade   = errors.New("upgrade in the app you subscribed in: your subscription there is billed by its store")
	ErrLowerPlan      = errors.New("you already have a higher plan: it keeps running until it ends")
	ErrUpgradeLength  = errors.New("upgrade to the same length as your current pass (a month to a month, a year to a year)")
	ErrUpgradePending = errors.New("an upgrade payment of yours is still open: pay it, or let it expire, first")
)

// Quote is what buying a subscription or item would cost the user now, on
// platform: on the web, a web purchase; in the apps, a store one.
func (s *Service) Quote(ctx context.Context, userID uuid.UUID, productCode string, platform entities.Platform) (*Quote, error) {
	db := s.db.WithContext(ctx)
	product, err := s.sellableProduct(ctx, db, productCode)
	if err != nil {
		return nil, err
	}
	if platform != entities.PlatformWeb {
		return s.storeQuote(db, userID, product, s.now())
	}
	return s.quote(db, userID, product, s.now())
}

// storeQuote works out a store purchase of product: the store's price, and
// what of the running plan is kept.
func (s *Service) storeQuote(tx *gorm.DB, userID uuid.UUID, product *entities.Product, now time.Time) (*Quote, error) {
	q := &Quote{Product: product, Kind: QuoteNew, Price: product.Price, Pay: product.Price}
	if product.Kind != entities.ProductSubscription || product.Days == nil || product.Plan == nil {
		return q, nil
	}
	q.Days = *product.Days
	var current entities.UserSubscription
	err := tx.Preload("Plan").Where("user_id = ? AND is_active AND expired_at > ?", userID, now).First(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return q, nil
	}
	if err != nil {
		return nil, err
	}
	q.Current = &current
	if current.StorePlatform != nil {
		return q, nil // the store changes its own subscription
	}
	if q.CarriedDays, err = carriedDays(tx, &current, product.Plan.ID, now); err != nil {
		return nil, err
	}
	return q, nil
}

// quote works out a purchase of product against the user's running
// subscription, at now.
func (s *Service) quote(tx *gorm.DB, userID uuid.UUID, product *entities.Product, now time.Time) (*Quote, error) {
	q := &Quote{Product: product, Kind: QuoteNew, Price: product.Price, Pay: product.Price}
	if product.Kind != entities.ProductSubscription || product.Days == nil || product.Plan == nil {
		return q, nil
	}
	q.Days = *product.Days
	q.Until = now.AddDate(0, 0, q.Days)

	var current entities.UserSubscription
	err := tx.Preload("Plan").Where("user_id = ? AND is_active AND expired_at > ?", userID, now).First(&current).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return q, nil
	}
	if err != nil {
		return nil, err
	}
	q.Current = &current
	if current.Plan == nil {
		return q, nil
	}
	if current.StorePlatform != nil && current.Renews {
		return nil, ErrStoreRenews
	}
	switch {
	case current.PlanID == product.Plan.ID:
		q.Kind = QuoteExtend
		q.Until = current.ExpiredAt.AddDate(0, 0, q.Days)
		return q, nil
	case current.Plan.Rank > product.Plan.Rank:
		return nil, ErrLowerPlan
	case current.StorePlatform != nil:
		return nil, ErrStoreUpgrade
	}

	q.Kind = QuoteUpgrade
	paid, err := paidPass(tx, &current)
	if err != nil {
		return nil, err
	}
	if paid == nil {
		// Given for free: no money off, but its days are kept at their worth
		// in the higher plan, after the ones bought. Any length.
		left := int(current.ExpiredAt.Sub(now).Hours() / 24)
		extra, err := services.PlanDays(tx, current.PlanID, product.Plan.ID, left)
		if err != nil {
			return nil, err
		}
		q.Days += extra
		q.Until = now.AddDate(0, 0, q.Days)
		return q, nil
	}
	if paid.Product.Days != q.Days {
		return nil, ErrUpgradeLength
	}
	q.CreditOrderID = &paid.ID
	q.Credit = math.Floor(current.ExpiredAt.Sub(now).Hours() / 24 * dayWorth(paid))
	if q.Credit < q.Price {
		q.Pay = q.Price - q.Credit
		return q, nil
	}
	// Worth the whole price or more: converted into days, nothing to pay.
	q.Pay = 0
	q.Converted = true
	q.Days = int(q.Credit / (q.Price / float64(*product.Days)))
	q.Until = now.AddDate(0, 0, q.Days)
	return q, nil
}

// paidPass is the web order the running subscription comes from, or nil
// when it was not paid on the web (a promotion, an admin, a store).
func paidPass(tx *gorm.DB, sub *entities.UserSubscription) (*entities.Order, error) {
	if sub.Source != entities.SubscriptionPaid || sub.OrderID == nil || sub.StorePlatform != nil {
		return nil, nil
	}
	var order entities.Order
	err := tx.First(&order, "id = ? AND status = ? AND platform = ?", *sub.OrderID, entities.OrderPaid, entities.PlatformWeb).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &order, nil
}

// dayWorth is what a day of a pass was worth: its price (what was paid and
// any credit used) over the days it gave.
func dayWorth(o *entities.Order) float64 {
	days := o.Product.Days
	if o.Days != nil {
		days = *o.Days
	}
	if days <= 0 {
		return 0
	}
	return (o.Amount + o.Credit) / float64(days)
}
