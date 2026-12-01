package payments

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

func TestSchemaGuarantees(t *testing.T) {
	f := newFixture(t)

	// A method can only point at a provider that supports it.
	other := f.provider("other_"+f.sfx, entities.ProviderGateway)
	err := f.db.Model(f.qris).Update("provider_id", other.ID).Error
	if err == nil || !strings.Contains(err.Error(), "payment_methods_provider_fkey") {
		t.Fatalf("pointing a method at a provider that does not support it: %v", err)
	}

	// An active method needs a provider.
	err = f.db.Model(f.qris).Updates(map[string]any{"provider_id": nil, "is_active": true}).Error
	if err == nil || !strings.Contains(err.Error(), "payment_methods_active_check") {
		t.Fatalf("an active method without a provider: %v", err)
	}
	// Inactive, it may have none.
	if err := f.db.Model(f.va).Updates(map[string]any{"provider_id": nil, "is_active": false}).Error; err != nil {
		t.Fatalf("an inactive method without a provider: %v", err)
	}

	// A product is one shape or the other.
	days, item := 30, "crush"
	bad := &entities.Product{Code: "bad_" + f.sfx, Name: "bad", Kind: entities.ProductSubscription, Days: &days, ItemType: &item, Price: 1, Currency: "IDR"}
	if err := f.db.Create(bad).Error; err == nil || !strings.Contains(err.Error(), "products_kind_check") {
		t.Fatalf("a subscription product without a plan: %v", err)
	}

	// An order's method must be one its provider supports.
	u := f.user("schema")
	o := &entities.Order{
		UserID: u.ID, ProductID: f.products["crush_10"].ID, Product: entities.ProductSnapshot{Code: "x"}, Amount: 1, Currency: "IDR",
		MethodID: f.qris.ID, ProviderID: f.storeP.ID, Platform: entities.PlatformWeb, Status: entities.OrderPending,
		Environment: entities.EnvSandbox, Number: "SWP-TEST-" + f.sfx,
	}
	if err := f.db.Omit("Method", "Provider").Create(o).Error; err == nil || !strings.Contains(err.Error(), "orders_provider_method_fkey") {
		t.Fatalf("an order paid with a method its provider does not support: %v", err)
	}
}

func TestMethodsOfferedPerPlatform(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	codes := func(product string, platform entities.Platform) []string {
		t.Helper()
		ms, err := f.svc.Methods(ctx, f.products[product].Code, platform)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, m := range ms {
			if strings.HasSuffix(m.Method.Code, f.sfx) {
				out = append(out, strings.TrimSuffix(m.Method.Code, "_"+f.sfx))
				if m.Method.MethodGroup == entities.MethodGroupStore && (m.StoreProductID == nil || *m.StoreProductID == "") {
					t.Errorf("store method %s without the store product id", m.Method.Code)
				}
			}
		}
		return out
	}
	if got := strings.Join(codes("premium_30", entities.PlatformWeb), ","); got != "qris,va" {
		t.Errorf("web methods = %s, want qris,va", got)
	}
	if got := strings.Join(codes("premium_30", entities.PlatformIOS), ","); got != "app" {
		t.Errorf("iOS methods = %s, want app", got)
	}
	// Not sold on Google Play: no store method there.
	if got := codes("ultimate_30", entities.PlatformAndroid); len(got) != 0 {
		t.Errorf("Android methods of a product not in Google Play = %v", got)
	}
	if _, err := f.svc.Methods(ctx, "nope", entities.PlatformWeb); !errors.Is(err, ErrProductUnavailable) {
		t.Errorf("an unknown product: %v", err)
	}
	if _, err := f.svc.Methods(ctx, f.products["premium_30"].Code, ""); !errors.Is(err, ErrPlatformRequired) {
		t.Errorf("no platform: %v", err)
	}
}

func TestCreateOrder(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	u := f.user("buyer")

	o := f.order(u, "premium_30")
	if o.Status != entities.OrderPending || o.Amount != 20000 || o.Currency != "IDR" || o.Platform != entities.PlatformWeb {
		t.Fatalf("order %+v", o)
	}
	if !regexp.MustCompile(`^SWP-\d{8}-[2-9A-HJKMNP-Z]{6}$`).MatchString(o.Number) {
		t.Errorf("number %q", o.Number)
	}
	if o.Product.Code != f.products["premium_30"].Code || o.Product.PlanName != f.plans["premium"].Name || o.Product.Days != 30 {
		t.Errorf("snapshot %+v", o.Product)
	}
	if len(f.gw.charges) != 1 || f.gw.charges[0].Channel != "qris" || f.gw.charges[0].Customer.Email != *u.Email {
		t.Fatalf("charges %+v", f.gw.charges)
	}
	saved := f.reload(o)
	if saved.Checkout == nil || saved.Checkout.QRString != "qr:ref-"+o.Number || saved.ProviderRef == nil || *saved.ProviderRef != "ref-"+o.Number || saved.ExpiresAt == nil {
		t.Fatalf("checkout not saved: %+v", saved)
	}
	if saved.Environment != entities.EnvSandbox || saved.Product.Days != 30 {
		t.Errorf("saved order %+v", saved)
	}

	// Polling: the user's own orders only.
	if got, err := f.svc.Order(ctx, u.ID, o.ID); err != nil || got.Method == nil || got.Method.Code != f.qris.Code {
		t.Errorf("own order: %v %+v", err, got)
	}
	if _, err := f.svc.Order(ctx, f.user("other").ID, o.ID); !errors.Is(err, ErrOrderNotFound) {
		t.Errorf("someone else's order: %v", err)
	}
	if list, total, err := f.svc.Orders(ctx, u.ID, repository.Page{Number: 1, Size: 10}); err != nil || total != 1 || len(list) != 1 {
		t.Errorf("history: %v %d %d", err, total, len(list))
	}

	refused := func(name string, want error, product, method string, platform entities.Platform) {
		t.Helper()
		if _, err := f.svc.CreateOrder(ctx, u.ID, product, method, platform); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", name, err, want)
		}
	}
	premium := f.products["premium_30"].Code
	refused("a store method", ErrStoreMethod, premium, f.appStore.Code, entities.PlatformIOS)
	refused("a web method on iOS", ErrMethodUnavailable, premium, f.qris.Code, entities.PlatformIOS)
	refused("no platform", ErrPlatformRequired, premium, f.qris.Code, "")
	refused("an unknown method", ErrMethodUnavailable, premium, "nope", entities.PlatformWeb)
	f.db.Model(f.va).Update("is_active", false)
	refused("an inactive method", ErrMethodUnavailable, premium, f.va.Code, entities.PlatformWeb)
	f.db.Model(f.products["ultimate_30"]).Update("is_active", false)
	refused("an inactive product", ErrProductUnavailable, f.products["ultimate_30"].Code, f.qris.Code, entities.PlatformWeb)
	f.db.Model(f.plans["plus"]).Update("is_active", false)
	plusDays := 7
	plusID := f.plans["plus"].ID
	plus := &entities.Product{Code: "plus_7_" + f.sfx, Name: "plus", Kind: entities.ProductSubscription, PlanID: &plusID, Days: &plusDays, Price: 1, Currency: "IDR", IsActive: true}
	f.db.Create(plus)
	refused("a product of an inactive plan", ErrProductUnavailable, plus.Code, f.qris.Code, entities.PlatformWeb)

	// A gateway that is not configured on this server.
	unconfigured := f.provider("gone_"+f.sfx, entities.ProviderGateway)
	gone := f.method("gone", entities.MethodGroupEwallet, entities.Platforms{entities.PlatformWeb}, unconfigured, "gopay", 0, 0, true)
	refused("a provider without an adapter", ErrMethodUnavailable, premium, gone.Code, entities.PlatformWeb)

	// The gateway refuses: the order is failed, not left pending.
	f.gw.failCharge = true
	refused("a charge the gateway refuses", ErrChargeFailed, premium, f.qris.Code, entities.PlatformWeb)
	var failed entities.Order
	f.db.Where("user_id = ? AND status = ?", u.ID, entities.OrderFailed).First(&failed)
	if failed.FailureReason == nil {
		t.Error("the refused charge's order is not failed with a reason")
	}
}

func TestPaidNotificationGrantsOnce(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	u := f.user("payer")
	o := f.order(u, "premium_30")

	f.notify("evt-1", o, entities.OrderPaid, amount(20000))
	paid := f.reload(o)
	if paid.Status != entities.OrderPaid || paid.PaidAt == nil || paid.Fee == nil || *paid.Fee != 140 || *paid.Net != 19860 {
		t.Fatalf("paid order %+v (fee %v)", paid, paid.Fee)
	}
	sub := f.subscription(u)
	if sub == nil || sub.PlanID != f.plans["premium"].ID || sub.Source != entities.SubscriptionPaid || sub.OrderID == nil || *sub.OrderID != o.ID {
		t.Fatalf("subscription %+v", sub)
	}
	until := sub.ExpiredAt
	if !approx(until, time.Now().AddDate(0, 0, 30)) {
		t.Fatalf("subscription until %v, want 30 days from now", until)
	}
	if e := f.event("evt-1", f.gateway); e.OrderID == nil || *e.OrderID != o.ID || e.ProcessedAt == nil || e.Error != nil {
		t.Fatalf("event %+v", e)
	}

	// The same notification again: acknowledged, not applied.
	f.notify("evt-1", o, entities.OrderPaid, amount(20000))
	// The same news under another id: recorded, ignored.
	f.notify("evt-2", o, entities.OrderPaid, amount(20000))
	if e := f.event("evt-2", f.gateway); e.Error == nil || !strings.Contains(*e.Error, "already paid") {
		t.Fatalf("replayed event %+v", e)
	}
	if n := f.events(f.gateway); n != 2 {
		t.Errorf("%d events, want 2", n)
	}
	if s := f.subscription(u); !s.ExpiredAt.Equal(until) {
		t.Fatalf("granted twice: until %v, then %v", until, s.ExpiredAt)
	}

	// A second pass extends from the end.
	o2 := f.order(u, "premium_30")
	f.notify("evt-3", o2, entities.OrderPaid, amount(20000))
	if s := f.subscription(u); !approx(s.ExpiredAt, until.AddDate(0, 0, 30)) || *s.OrderID != o2.ID {
		t.Fatalf("second pass: until %v, want %v", s.ExpiredAt, until.AddDate(0, 0, 30))
	}

	// Consumables add to the balance.
	o3 := f.order(u, "crush_10")
	f.notify("evt-4", o3, entities.OrderPaid, amount(15000))
	if n := f.balance(u, "crush"); n != 10 {
		t.Fatalf("crushes = %d, want 10", n)
	}

	// A forged notification changes nothing and is not recorded.
	o4 := f.order(u, "crush_10")
	err := f.svc.HandleWebhook(ctx, f.gw.code, nil, body(fakeNotification{ID: "evt-forged", Ref: *o4.ProviderRef, Status: "paid", Amount: amount(15000)}))
	if !errors.Is(err, ErrUnverified) {
		t.Fatalf("forged notification: %v", err)
	}
	if f.reload(o4).Status != entities.OrderPending || f.events(f.gateway) != 4 {
		t.Fatal("a forged notification had an effect")
	}
	if err := f.svc.HandleWebhook(ctx, "nobody", signed(), []byte(`{}`)); !errors.Is(err, ErrUnknownProvider) {
		t.Fatalf("unknown provider: %v", err)
	}
}

func TestAmountMismatchGrantsNothing(t *testing.T) {
	f := newFixture(t)
	u := f.user("short")
	o := f.order(u, "premium_30")
	f.notify("evt-short", o, entities.OrderPaid, amount(2000))
	got := f.reload(o)
	if got.Status != entities.OrderFailed || got.FailureReason == nil || !strings.Contains(*got.FailureReason, "differs") {
		t.Fatalf("order %+v", got)
	}
	if f.subscription(u) != nil {
		t.Fatal("a short payment granted a subscription")
	}
	if e := f.event("evt-short", f.gateway); e.Error == nil {
		t.Fatal("the mismatch is not on the event")
	}
}

func TestFailedExpiredAndRefunded(t *testing.T) {
	f := newFixture(t)
	u := f.user("unlucky")

	failed := f.order(u, "crush_10")
	f.notify("evt-f", failed, entities.OrderFailed, nil)
	expired := f.order(u, "crush_10")
	f.notify("evt-e", expired, entities.OrderExpired, nil)
	if f.reload(failed).Status != entities.OrderFailed || f.reload(expired).Status != entities.OrderExpired {
		t.Fatal("failed or expired not applied")
	}
	// Settled is settled: a late payment of an expired order is only noted.
	f.notify("evt-late", expired, entities.OrderPaid, amount(15000))
	if f.reload(expired).Status != entities.OrderExpired || f.balance(u, "crush") != 0 {
		t.Fatal("an expired order became paid")
	}
	if e := f.event("evt-late", f.gateway); e.Error == nil || !strings.Contains(*e.Error, "cannot become paid") {
		t.Fatalf("late event %+v", e)
	}
	// Only a paid order can be refunded.
	f.notify("evt-rf0", failed, entities.OrderRefunded, nil)
	if f.reload(failed).Status != entities.OrderFailed {
		t.Fatal("a failed order was refunded")
	}

	// Refunds take back what was given: crushes left, never below zero...
	crushes := f.order(u, "crush_10")
	f.notify("evt-c", crushes, entities.OrderPaid, amount(15000))
	f.db.Model(&entities.UserConsumable{}).Where("user_id = ? AND item_type = 'crush'", u.ID).Update("amount", 4)
	f.notify("evt-c-rf", crushes, entities.OrderRefunded, nil)
	if got := f.reload(crushes); got.Status != entities.OrderRefunded || got.RefundedAt == nil {
		t.Fatalf("refunded order %+v", got)
	}
	if n := f.balance(u, "crush"); n != 0 {
		t.Fatalf("crushes after the refund = %d, want 0", n)
	}

	// ...and the pass's days.
	pass1 := f.order(u, "premium_30")
	f.notify("evt-p1", pass1, entities.OrderPaid, amount(20000))
	pass2 := f.order(u, "premium_30")
	f.notify("evt-p2", pass2, entities.OrderPaid, amount(20000))
	until := f.subscription(u).ExpiredAt
	f.notify("evt-p1-rf", pass1, entities.OrderRefunded, nil)
	if s := f.subscription(u); !approx(s.ExpiredAt, until.AddDate(0, 0, -30)) {
		t.Fatalf("after one refund: until %v, want %v", s.ExpiredAt, until.AddDate(0, 0, -30))
	}
	f.notify("evt-p2-rf", pass2, entities.OrderRefunded, nil)
	if s := f.subscription(u); s.ExpiredAt.After(time.Now()) {
		t.Fatalf("after both refunds the subscription still runs until %v", s.ExpiredAt)
	}
}

func TestStoreEvents(t *testing.T) {
	f := newFixture(t)
	u := f.user("ios")
	apple := *f.products["premium_30"].AppleProductID
	periodEnd := time.Now().Add(30 * 24 * time.Hour).Truncate(time.Second)

	// A purchase: a paid order, and the subscription runs to the store's period end.
	f.storeEvent(fakeStoreEvent{ID: "s-1", Kind: "purchase", User: u.ID.String(), Platform: "ios", Product: apple, Tx: "tx-1", OriginalTx: "tx-1", Price: amount(4.99), Currency: "usd", PeriodEnd: &periodEnd})
	var first entities.Order
	if err := f.db.Where("provider_id = ? AND provider_ref = ?", f.storeP.ID, "tx-1").First(&first).Error; err != nil {
		t.Fatal(err)
	}
	if first.Status != entities.OrderPaid || first.MethodID != f.appStore.ID || first.Platform != entities.PlatformIOS || first.IsRenewal ||
		first.Amount != 4.99 || first.Currency != "USD" || first.StoreOriginalRef == nil || first.Environment != entities.EnvProduction {
		t.Fatalf("store order %+v", first)
	}
	if first.Fee == nil || *first.Fee != 0.75 {
		t.Errorf("store fee %v, want 15%% of 4.99", first.Fee)
	}
	sub := f.subscription(u)
	if sub == nil || !sub.ExpiredAt.Equal(periodEnd) || *sub.OrderID != first.ID || sub.PlanID != f.plans["premium"].ID {
		t.Fatalf("subscription %+v, want until %v", sub, periodEnd)
	}

	// The same event again changes nothing.
	f.storeEvent(fakeStoreEvent{ID: "s-1", Kind: "purchase", User: u.ID.String(), Platform: "ios", Product: apple, Tx: "tx-1", OriginalTx: "tx-1", PeriodEnd: &periodEnd})
	var count int64
	f.db.Model(&entities.Order{}).Where("provider_id = ?", f.storeP.ID).Count(&count)
	if count != 1 {
		t.Fatalf("%d store orders after a repeated event", count)
	}

	// A renewal: another order, and the store's new period end (replacing,
	// not adding to, the period it continues).
	next := periodEnd.Add(30 * 24 * time.Hour)
	f.storeEvent(fakeStoreEvent{ID: "s-2", Kind: "renewal", User: u.ID.String(), Platform: "ios", Product: apple, Tx: "tx-2", OriginalTx: "tx-1", PeriodEnd: &next})
	var renewal entities.Order
	f.db.Where("provider_id = ? AND provider_ref = ?", f.storeP.ID, "tx-2").First(&renewal)
	if !renewal.IsRenewal || renewal.Amount != 20000 || renewal.Currency != "IDR" {
		t.Fatalf("renewal %+v", renewal)
	}
	if s := f.subscription(u); !s.ExpiredAt.Equal(next) || *s.OrderID != renewal.ID {
		t.Fatalf("after the renewal: until %v, want %v", s.ExpiredAt, next)
	}

	// Cancellation: recorded only.
	f.storeEvent(fakeStoreEvent{ID: "s-3", Kind: "cancellation", User: u.ID.String(), Platform: "ios", Product: apple, Tx: "tx-2", OriginalTx: "tx-1"})
	if s := f.subscription(u); !s.ExpiredAt.Equal(next) {
		t.Fatal("a cancellation ended the subscription")
	}

	// A refund ends access now.
	f.storeEvent(fakeStoreEvent{ID: "s-4", Kind: "refund", User: u.ID.String(), Platform: "ios", Product: apple, Tx: "tx-2", OriginalTx: "tx-1"})
	if got := f.reload(&renewal); got.Status != entities.OrderRefunded {
		t.Fatalf("refunded renewal %+v", got)
	}
	if s := f.subscription(u); s.ExpiredAt.After(time.Now()) {
		t.Fatalf("after the refund the subscription runs until %v", s.ExpiredAt)
	}

	// An unknown product and an unknown user are recorded with the reason.
	f.storeEvent(fakeStoreEvent{ID: "s-5", Kind: "purchase", User: u.ID.String(), Platform: "ios", Product: "nope", Tx: "tx-5"})
	if e := f.event("s-5", f.storeP); e.Error == nil || !strings.Contains(*e.Error, "unknown store product") || e.OrderID != nil {
		t.Fatalf("unknown product event %+v", e)
	}
	f.storeEvent(fakeStoreEvent{ID: "s-6", Kind: "purchase", User: uuid.NewString(), Platform: "ios", Product: apple, Tx: "tx-6"})
	if e := f.event("s-6", f.storeP); e.Error == nil || !strings.Contains(*e.Error, "unknown user") {
		t.Fatalf("unknown user event %+v", e)
	}

	// Consumables bought in the store add items, and a refund takes them back.
	a := f.user("android")
	crushID := "google_crush_" + f.sfx
	f.db.Model(f.products["crush_10"]).Update("google_product_id", crushID)
	f.storeEvent(fakeStoreEvent{ID: "s-7", Kind: "purchase", User: a.ID.String(), Platform: "android", Product: crushID, Tx: "gpa-1"})
	if n := f.balance(a, "crush"); n != 10 {
		t.Fatalf("crushes = %d", n)
	}
	f.storeEvent(fakeStoreEvent{ID: "s-8", Kind: "refund", User: a.ID.String(), Platform: "android", Product: crushID, Tx: "gpa-1"})
	if n := f.balance(a, "crush"); n != 0 {
		t.Fatalf("crushes after the refund = %d", n)
	}

	// An expiration ends a store subscription; it leaves one from elsewhere alone.
	b := f.user("expiring")
	end := time.Now().Add(10 * 24 * time.Hour).Truncate(time.Second)
	f.storeEvent(fakeStoreEvent{ID: "s-9", Kind: "purchase", User: b.ID.String(), Platform: "ios", Product: apple, Tx: "tx-9", OriginalTx: "tx-9", PeriodEnd: &end})
	f.storeEvent(fakeStoreEvent{ID: "s-10", Kind: "expiration", User: b.ID.String(), Platform: "ios", Product: apple, Tx: "tx-9", OriginalTx: "tx-9"})
	if s := f.subscription(b); s.ExpiredAt.After(time.Now()) {
		t.Fatal("an expiration left the store subscription running")
	}
}

// A store subscription bought while a higher web pass runs takes over now
// (the store bills it), and what is left of the pass is kept at its worth,
// as days of the store's plan after its period: 30 Ultimate days (30 000)
// are 45 of Premium.
func TestStorePurchaseKeepsAHigherPassWorth(t *testing.T) {
	f := newFixture(t)
	u := f.user("both")
	pass := f.order(u, "ultimate_30")
	f.notify("evt-u", pass, entities.OrderPaid, amount(30000))

	soon := time.Now().Add(7 * 24 * time.Hour).Truncate(time.Second)
	f.storeEvent(fakeStoreEvent{ID: "k-1", Kind: "purchase", User: u.ID.String(), Platform: "ios", Product: *f.products["premium_30"].AppleProductID, Tx: "k-tx", OriginalTx: "k-tx", PeriodEnd: &soon})
	s := f.subscription(u)
	if s.PlanID != f.plans["premium"].ID || s.CarriedDays != 45 || !approx(s.ExpiredAt, soon.AddDate(0, 0, 45)) {
		t.Fatalf("subscription %v carried %d until %v, want premium, 45 days after %v", s.PlanID, s.CarriedDays, s.ExpiredAt, soon)
	}
}

func TestReportCountsEveryChannel(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	from := time.Now().Add(-time.Hour)
	u := f.user("reported")

	web := f.order(u, "premium_30")
	f.notify("r-1", web, entities.OrderPaid, amount(20000))
	refunded := f.order(u, "crush_10")
	f.notify("r-2", refunded, entities.OrderPaid, amount(15000))
	f.notify("r-3", refunded, entities.OrderRefunded, nil)
	f.order(u, "crush_10") // pending: not a sale
	f.storeEvent(fakeStoreEvent{ID: "r-4", Kind: "purchase", User: u.ID.String(), Platform: "ios", Product: *f.products["premium_30"].AppleProductID, Tx: "r-tx"})

	report, err := f.svc.Report(ctx, from, time.Now().Add(time.Hour), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	row := func(rows []ReportRow, key string) ReportRow {
		for _, r := range rows {
			if r.Key == key && r.Currency == "IDR" {
				return r
			}
		}
		t.Fatalf("no row %q in %+v", key, rows)
		return ReportRow{}
	}
	gw := row(report.ByProvider, f.gw.code)
	if gw.Count != 2 || gw.Gross != 35000 || gw.RefundCount != 1 || gw.Refunded != 15000 || gw.Fee != 245 || gw.Net != 34755 {
		t.Errorf("gateway row %+v", gw)
	}
	st := row(report.ByProvider, f.store.code)
	if st.Count != 1 || st.Gross != 20000 || st.Fee != 3000 {
		t.Errorf("store row %+v", st)
	}
	if r := row(report.ByProduct, f.products["premium_30"].Code); r.Count != 2 || r.Gross != 40000 {
		t.Errorf("product row %+v", r)
	}
	if r := row(report.ByPlatform, "ios"); r.Count < 1 {
		t.Errorf("ios row %+v", r)
	}
	if r := row(report.ByMethod, f.qris.Code); r.Count != 2 {
		t.Errorf("method row %+v", r)
	}
	if r := row(report.ByDay, time.Now().UTC().Format(time.DateOnly)); r.Count < 3 {
		t.Errorf("day row %+v", r)
	}
	if r := row(report.Totals, ""); r.Count < 3 {
		t.Errorf("totals %+v", r)
	}
}

func TestExpireOrders(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	u := f.user("late")
	past := time.Now().Add(-time.Hour)

	unpaid := f.order(u, "crush_10")
	paidLate := f.order(u, "crush_10")
	fresh := f.order(u, "crush_10")
	f.db.Model(&entities.Order{}).Where("id IN ?", []uuid.UUID{unpaid.ID, paidLate.ID}).Update("expires_at", past)
	// The notification of this one never came; the gateway knows it was paid.
	f.gw.statuses[*paidLate.ProviderRef] = Notification{EventID: "st-1", ProviderRef: *paidLate.ProviderRef, Status: entities.OrderPaid, Amount: amount(15000)}

	if _, err := f.svc.ExpireOrders(ctx); err != nil {
		t.Fatal(err)
	}
	if s := f.reload(unpaid).Status; s != entities.OrderExpired {
		t.Errorf("unpaid order is %s, want expired", s)
	}
	if s := f.reload(paidLate).Status; s != entities.OrderPaid {
		t.Errorf("order paid without a notification is %s, want paid", s)
	}
	if s := f.reload(fresh).Status; s != entities.OrderPending {
		t.Errorf("order before its deadline is %s, want pending", s)
	}
	if n := f.balance(u, "crush"); n != 10 {
		t.Errorf("crushes = %d, want the late-paid order's 10", n)
	}
}

// The app's catalog: active products of active plans, with their features.
func TestCatalogListsActiveProducts(t *testing.T) {
	f := newFixture(t)
	f.db.Create(&entities.SubscriptionPlanFeature{PlanID: f.plans["premium"].ID, FeatureKey: "see_likes", IsActive: true})
	f.db.Model(f.products["ultimate_30"]).Update("is_active", false)
	products, err := impl.NewSubscriptionRepository(f.db).ActiveProducts(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	seen := map[string]*entities.Product{}
	for i := range products {
		seen[products[i].Code] = &products[i]
	}
	premium := seen[f.products["premium_30"].Code]
	if premium == nil || premium.Plan == nil || len(premium.Plan.Features) != 1 {
		t.Fatalf("premium product %+v", premium)
	}
	if seen[f.products["crush_10"].Code] == nil {
		t.Error("the crush product is missing")
	}
	if seen[f.products["ultimate_30"].Code] != nil {
		t.Error("an inactive product is listed")
	}
}
