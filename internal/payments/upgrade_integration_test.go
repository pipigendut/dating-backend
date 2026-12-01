package payments

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
	"gorm.io/gorm"
)

// endsIn sets when the user's subscription ends, as if time had passed.
func (f *fixture) endsIn(u *entities.User, d time.Duration) {
	f.t.Helper()
	if err := f.db.Model(&entities.UserSubscription{}).Where("user_id = ?", u.ID).
		Update("expired_at", time.Now().Add(d)).Error; err != nil {
		f.t.Fatal(err)
	}
}

func (f *fixture) quote(u *entities.User, product string) (*Quote, error) {
	return f.svc.Quote(context.Background(), u.ID, f.products[product].Code, entities.PlatformWeb)
}

func (f *fixture) paidPass(u *entities.User, product string, price float64) *entities.Order {
	f.t.Helper()
	o := f.order(u, product)
	f.notify("paid-"+o.Number, o, entities.OrderPaid, amount(price))
	return o
}

const day = 24 * time.Hour

func TestExtendAndLowerPlans(t *testing.T) {
	f := newFixture(t)
	u := f.user("ext")
	f.subscriptionProduct("plus_30", "plus", 30, 10000, "", "")
	f.paidPass(u, "premium_30", 20000)
	end := f.subscription(u).ExpiredAt

	q, err := f.quote(u, "premium_30")
	if err != nil || q.Kind != QuoteExtend || q.Pay != 20000 || q.Credit != 0 || !approx(q.Until, end.AddDate(0, 0, 30)) {
		t.Fatalf("extend quote = %+v, %v", q, err)
	}
	if _, err := f.quote(u, "plus_30"); !errors.Is(err, ErrLowerPlan) {
		t.Fatalf("a lower plan while a higher one runs: %v", err)
	}
	if _, err := f.svc.CreateOrder(context.Background(), u.ID, f.products["plus_30"].Code, f.qris.Code, entities.PlatformWeb); !errors.Is(err, ErrLowerPlan) {
		t.Fatalf("ordering a lower plan: %v", err)
	}
}

// An upgrade takes the pass's remaining worth off the price, starts now,
// and is to the same length.
func TestUpgradeTakesTheRemainingWorthOff(t *testing.T) {
	f := newFixture(t)
	u := f.user("up")
	f.subscriptionProduct("ultimate_365", "ultimate", 365, 360000, "", "")
	pass := f.paidPass(u, "premium_30", 20000)
	f.endsIn(u, 15*day) // half of it left: worth 10 000

	if _, err := f.quote(u, "ultimate_365"); !errors.Is(err, ErrUpgradeLength) {
		t.Fatalf("a month to a year: %v", err)
	}
	q, err := f.quote(u, "ultimate_30")
	if err != nil || q.Kind != QuoteUpgrade || q.Price != 30000 || q.Credit < 9990 || q.Credit > 10000 || q.Pay != q.Price-q.Credit || q.Days != 30 || q.Converted {
		t.Fatalf("upgrade quote = %+v, %v", q, err)
	}

	o := f.order(u, "ultimate_30")
	if o.Amount != q.Pay || o.Credit != q.Credit || o.CreditOrderID == nil || *o.CreditOrderID != pass.ID || o.Days == nil || *o.Days != 30 {
		t.Fatalf("upgrade order = amount %v credit %v from %v days %v", o.Amount, o.Credit, o.CreditOrderID, o.Days)
	}
	// One upgrade at a time from the same pass.
	if _, err := f.svc.CreateOrder(context.Background(), u.ID, f.products["ultimate_30"].Code, f.qris.Code, entities.PlatformWeb); !errors.Is(err, ErrUpgradePending) {
		t.Fatalf("a second upgrade while the first is unpaid: %v", err)
	}

	f.notify("paid-up", o, entities.OrderPaid, amount(o.Amount))
	sub := f.subscription(u)
	if sub.PlanID != f.plans["ultimate"].ID || !approx(sub.ExpiredAt, time.Now().AddDate(0, 0, 30)) || !approx(sub.StartedAt, time.Now()) {
		t.Fatalf("after the upgrade: %+v", sub)
	}

	// Refunding the upgrade gives back only what its payment bought (about
	// 20 of the 30 days); the credit's days stay.
	f.notify("refund-up", o, entities.OrderRefunded, nil)
	if sub := f.subscription(u); !approx(sub.ExpiredAt, time.Now().AddDate(0, 0, 10)) {
		t.Fatalf("after refunding the upgrade: ends %v, want in about 10 days", sub.ExpiredAt)
	}
}

// A refunded pass whose worth an upgrade used takes that credit back.
func TestRefundingACreditedPass(t *testing.T) {
	f := newFixture(t)
	u := f.user("cred")
	pass := f.paidPass(u, "premium_30", 20000)
	f.endsIn(u, 15*day)
	up := f.order(u, "ultimate_30")
	f.notify("paid-up", up, entities.OrderPaid, amount(up.Amount))

	f.notify("refund-pass", pass, entities.OrderRefunded, nil)
	// The credit (just under 10 000) was about 10 days of Ultimate; what
	// comes off is rounded down, in the user's favour: 20 or 21 days left.
	sub := f.subscription(u)
	left := time.Until(sub.ExpiredAt)
	if sub.PlanID != f.plans["ultimate"].ID || left < 20*day-time.Minute || left > 21*day+time.Minute {
		t.Fatalf("after refunding the credited pass: %v for %v, want Ultimate for 20 or 21 days", sub.PlanID, left)
	}
}

// A pass worth the whole price or more converts into days: nothing to pay.
func TestUpgradeConvertsWhenTheCreditCoversThePrice(t *testing.T) {
	f := newFixture(t)
	u := f.user("conv")
	f.paidPass(u, "premium_30", 20000)
	f.endsIn(u, 60*day) // worth 40 000, more than Ultimate's 30 000

	q, err := f.quote(u, "ultimate_30")
	if err != nil || q.Pay != 0 || !q.Converted || q.Days < 39 || q.Days > 40 {
		t.Fatalf("conversion quote = %+v, %v", q, err)
	}
	o, err := f.svc.CreateOrder(context.Background(), u.ID, f.products["ultimate_30"].Code, "", entities.PlatformWeb)
	if err != nil || o.Status != entities.OrderPaid || o.Amount != 0 || o.Days == nil || *o.Days != q.Days {
		t.Fatalf("conversion order = %+v, %v", o, err)
	}
	if sub := f.subscription(u); sub.PlanID != f.plans["ultimate"].ID || !approx(sub.ExpiredAt, time.Now().AddDate(0, 0, q.Days)) {
		t.Fatalf("after converting: %+v", sub)
	}
}

// From a plan given for free nothing comes off the price, but its days are
// kept at their worth.
func TestUpgradeFromAFreePlanKeepsItsDays(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	u := f.user("free")
	f.subscriptionProduct("plus_30", "plus", 30, 10000, "", "")
	if err := f.db.Transaction(func(tx *gorm.DB) error {
		_, _, err := services.GrantSubscription(tx, services.SubscriptionGrant{
			UserID: u.ID, Plan: f.plans["plus"], Days: 30, Source: entities.SubscriptionPromo,
		}, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	q, err := f.svc.Quote(ctx, u.ID, f.products["ultimate_30"].Code, entities.PlatformWeb)
	// 30 Plus days are worth 10 000: 10 days of Ultimate on top.
	if err != nil || q.Kind != QuoteUpgrade || q.Credit != 0 || q.Pay != 30000 || q.Days < 39 || q.Days > 40 {
		t.Fatalf("upgrade from a promo = %+v, %v", q, err)
	}
}

// Days of a lower plan given on top of a higher one count for their worth.
func TestLowerPlanDaysAreConverted(t *testing.T) {
	f := newFixture(t)
	u := f.user("promo")
	f.subscriptionProduct("plus_30", "plus", 30, 10000, "", "")
	f.paidPass(u, "ultimate_30", 30000)
	end := f.subscription(u).ExpiredAt
	if err := f.db.Transaction(func(tx *gorm.DB) error {
		_, _, err := services.GrantSubscription(tx, services.SubscriptionGrant{
			UserID: u.ID, Plan: f.plans["plus"], Days: 30, Source: entities.SubscriptionPromo,
		}, time.Now())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	// 30 Plus days (10 000) are 10 Ultimate days.
	if sub := f.subscription(u); sub.PlanID != f.plans["ultimate"].ID || !approx(sub.ExpiredAt, end.AddDate(0, 0, 10)) {
		t.Fatalf("after a Plus promo on Ultimate: until %v, want %v", sub.ExpiredAt, end.AddDate(0, 0, 10))
	}
}

// A store subscription that renews is not bought over on the web; its
// renewal follows the store.
func TestStoreSubscriptionsAndTheWeb(t *testing.T) {
	f := newFixture(t)
	u := f.user("store")
	end := time.Now().AddDate(0, 1, 0).Truncate(time.Second)
	f.storeEvent(fakeStoreEvent{ID: "st-1", Kind: "purchase", User: u.ID.String(), Platform: "android",
		Product: *f.products["premium_30"].GoogleProductID, Tx: "gpa-1", OriginalTx: "gpa-1", PeriodEnd: &end})
	sub := f.subscription(u)
	if sub.StorePlatform == nil || *sub.StorePlatform != entities.PlatformAndroid || !sub.Renews {
		t.Fatalf("store subscription = %+v", sub)
	}
	for _, p := range []string{"premium_30", "ultimate_30"} {
		if _, err := f.quote(u, p); !errors.Is(err, ErrStoreRenews) {
			t.Fatalf("%s on the web while the store renews: %v", p, err)
		}
	}

	// Renewal turned off in the store: it can be extended on the web, not
	// upgraded there.
	f.storeEvent(fakeStoreEvent{ID: "st-2", Kind: "cancellation", User: u.ID.String(), Platform: "android",
		Product: *f.products["premium_30"].GoogleProductID, Tx: "gpa-1", OriginalTx: "gpa-1"})
	if sub := f.subscription(u); sub.Renews {
		t.Fatal("renewal still on after the cancellation")
	}
	if q, err := f.quote(u, "premium_30"); err != nil || q.Kind != QuoteExtend {
		t.Fatalf("extending a store subscription with renewal off: %+v, %v", q, err)
	}
	if _, err := f.quote(u, "ultimate_30"); !errors.Is(err, ErrStoreUpgrade) {
		t.Fatalf("upgrading a store subscription on the web: %v", err)
	}

	// Turned back on.
	f.storeEvent(fakeStoreEvent{ID: "st-3", Kind: "uncancellation", User: u.ID.String(), Platform: "android",
		Product: *f.products["premium_30"].GoogleProductID, Tx: "gpa-1", OriginalTx: "gpa-1"})
	if sub := f.subscription(u); !sub.Renews {
		t.Fatal("renewal not back on")
	}
}

// A store subscription bought while a web pass runs starts now; what is left
// of the pass runs on after the store's period, through its renewals, and
// stays when the store ends it.
func TestStoreSubscriptionCarriesAWebPass(t *testing.T) {
	f := newFixture(t)
	u := f.user("carry")
	f.paidPass(u, "premium_30", 20000)
	f.endsIn(u, 15*day) // worth 10 000: 10 days of Ultimate
	// The app shows it before buying.
	if q, err := f.svc.Quote(context.Background(), u.ID, f.products["ultimate_30"].Code, entities.PlatformIOS); err != nil || q.CarriedDays != 10 {
		t.Fatalf("store quote = %+v, %v", q, err)
	}

	period := time.Now().AddDate(0, 1, 0).Truncate(time.Second)
	f.storeEvent(fakeStoreEvent{ID: "c-1", Kind: "purchase", User: u.ID.String(), Platform: "ios",
		Product: *f.products["ultimate_30"].AppleProductID, Tx: "ipc-1", OriginalTx: "ipc-1", PeriodEnd: &period})
	sub := f.subscription(u)
	if sub.PlanID != f.plans["ultimate"].ID || sub.CarriedDays != 10 || !approx(sub.ExpiredAt, period.AddDate(0, 0, 10)) || !approx(sub.StartedAt, time.Now()) {
		t.Fatalf("store over a web pass: plan %v carried %d until %v", sub.PlanID, sub.CarriedDays, sub.ExpiredAt)
	}

	next := period.AddDate(0, 1, 0)
	f.storeEvent(fakeStoreEvent{ID: "c-2", Kind: "renewal", User: u.ID.String(), Platform: "ios",
		Product: *f.products["ultimate_30"].AppleProductID, Tx: "ipc-2", OriginalTx: "ipc-1", PeriodEnd: &next})
	if sub := f.subscription(u); sub.CarriedDays != 10 || !approx(sub.ExpiredAt, next.AddDate(0, 0, 10)) {
		t.Fatalf("after a renewal: carried %d until %v", sub.CarriedDays, sub.ExpiredAt)
	}

	f.storeEvent(fakeStoreEvent{ID: "c-3", Kind: "expiration", User: u.ID.String(), Platform: "ios",
		Product: *f.products["ultimate_30"].AppleProductID, Tx: "ipc-2", OriginalTx: "ipc-1"})
	sub = f.subscription(u)
	if sub.StorePlatform != nil || sub.Renews || sub.CarriedDays != 0 || !approx(sub.ExpiredAt, time.Now().AddDate(0, 0, 10)) {
		t.Fatalf("after the store ended it: %+v", sub)
	}
}

// Days bought on the web for a store subscription whose renewal is off are
// kept when renewal is turned back on and it renews.
func TestWebDaysOnAStoreSubscriptionSurviveARenewal(t *testing.T) {
	f := newFixture(t)
	u := f.user("keep")
	period := time.Now().AddDate(0, 1, 0).Truncate(time.Second)
	f.storeEvent(fakeStoreEvent{ID: "k-1", Kind: "purchase", User: u.ID.String(), Platform: "ios",
		Product: *f.products["premium_30"].AppleProductID, Tx: "ios-1", OriginalTx: "ios-1", PeriodEnd: &period})
	f.storeEvent(fakeStoreEvent{ID: "k-2", Kind: "cancellation", User: u.ID.String(), Platform: "ios",
		Product: *f.products["premium_30"].AppleProductID, Tx: "ios-1", OriginalTx: "ios-1"})
	f.paidPass(u, "premium_30", 20000)
	if sub := f.subscription(u); sub.CarriedDays != 30 || sub.StorePlatform == nil {
		t.Fatalf("web days on a store subscription: %+v", sub)
	}
	f.storeEvent(fakeStoreEvent{ID: "k-3", Kind: "uncancellation", User: u.ID.String(), Platform: "ios",
		Product: *f.products["premium_30"].AppleProductID, Tx: "ios-1", OriginalTx: "ios-1"})
	next := period.AddDate(0, 1, 0)
	f.storeEvent(fakeStoreEvent{ID: "k-4", Kind: "renewal", User: u.ID.String(), Platform: "ios",
		Product: *f.products["premium_30"].AppleProductID, Tx: "ios-2", OriginalTx: "ios-1", PeriodEnd: &next})
	if sub := f.subscription(u); !approx(sub.ExpiredAt, next.AddDate(0, 0, 30)) {
		t.Fatalf("after the renewal: until %v, want %v", sub.ExpiredAt, next.AddDate(0, 0, 30))
	}
}
