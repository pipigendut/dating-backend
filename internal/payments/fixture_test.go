package payments

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/testdb"
	"gorm.io/gorm"
)

// fixture is a gateway and a store provider of its own, with methods and
// products of its own: tests share the database, so codes carry a suffix.
type fixture struct {
	t   *testing.T
	db  *gorm.DB
	svc *Service
	sfx string

	gw       *fakeGateway
	store    *fakeStore
	gateway  *entities.PaymentProvider
	storeP   *entities.PaymentProvider
	qris     *entities.PaymentMethod // web, active, 0.7% fee
	va       *entities.PaymentMethod // web, active, 4000 flat
	appStore *entities.PaymentMethod
	play     *entities.PaymentMethod

	plans    map[string]*entities.SubscriptionPlan
	products map[string]*entities.Product
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := testdb.Open(t)
	sfx := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	f := &fixture{t: t, db: db, sfx: sfx, plans: map[string]*entities.SubscriptionPlan{}, products: map[string]*entities.Product{}}

	reg := NewRegistry()
	f.gw = &fakeGateway{code: "gw_" + sfx, statuses: map[string]Notification{}}
	f.store = &fakeStore{code: "st_" + sfx}
	reg.AddGateway(f.gw, entities.EnvSandbox)
	reg.AddStore(f.store)
	f.svc = NewService(db, reg)

	f.gateway = f.provider(f.gw.code, entities.ProviderGateway)
	f.storeP = f.provider(f.store.code, entities.ProviderStore)
	web := entities.Platforms{entities.PlatformWeb}
	f.qris = f.method("qris", entities.MethodGroupQRIS, web, f.gateway, "qris", 0, 0.7, true)
	f.va = f.method("va", entities.MethodGroupVA, web, f.gateway, "bca", 4000, 0, true)
	f.appStore = f.method("app", entities.MethodGroupStore, entities.Platforms{entities.PlatformIOS}, f.storeP, "app_store", 0, 15, true)
	f.play = f.method("play", entities.MethodGroupStore, entities.Platforms{entities.PlatformAndroid}, f.storeP, "play_store", 0, 15, true)

	for rank, name := range []string{"plus", "premium", "ultimate"} {
		p := &entities.SubscriptionPlan{Name: name + "-" + sfx, IsActive: true, Rank: rank + 1}
		if err := db.Create(p).Error; err != nil {
			t.Fatal(err)
		}
		f.plans[name] = p
	}
	f.subscriptionProduct("premium_30", "premium", 30, 20000, "apple_premium_1m_"+sfx, "google_premium_1m_"+sfx)
	f.subscriptionProduct("ultimate_30", "ultimate", 30, 30000, "apple_ultimate_1m_"+sfx, "")
	f.consumableProduct("crush_10", "crush", 10, 15000)
	return f
}

func (f *fixture) provider(code string, kind entities.ProviderKind) *entities.PaymentProvider {
	f.t.Helper()
	p := &entities.PaymentProvider{Code: code, Name: code, Kind: kind, IsActive: true}
	if err := f.db.Create(p).Error; err != nil {
		f.t.Fatal(err)
	}
	return p
}

// method creates a method supported by provider, handled by it, active or not.
func (f *fixture) method(code string, group entities.MethodGroup, platforms entities.Platforms, provider *entities.PaymentProvider, channel string, feeFlat, feePercent float64, active bool) *entities.PaymentMethod {
	f.t.Helper()
	m := &entities.PaymentMethod{Code: code + "_" + f.sfx, Name: code, MethodGroup: group, Platforms: platforms}
	if err := f.db.Create(m).Error; err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.Create(&entities.ProviderMethod{ProviderID: provider.ID, MethodID: m.ID, ProviderChannel: channel, FeeFlat: feeFlat, FeePercent: feePercent}).Error; err != nil {
		f.t.Fatal(err)
	}
	if err := f.db.Model(m).Updates(map[string]any{"provider_id": provider.ID, "is_active": active}).Error; err != nil {
		f.t.Fatal(err)
	}
	m.ProviderID, m.IsActive = &provider.ID, active
	return m
}

func (f *fixture) subscriptionProduct(code, plan string, days int, price float64, apple, google string) *entities.Product {
	f.t.Helper()
	planID := f.plans[plan].ID
	p := &entities.Product{Code: code + "_" + f.sfx, Name: code, Kind: entities.ProductSubscription, PlanID: &planID, Days: &days, Price: price, Currency: "IDR", IsActive: true}
	if apple != "" {
		p.AppleProductID = &apple
	}
	if google != "" {
		p.GoogleProductID = &google
	}
	if err := f.db.Create(p).Error; err != nil {
		f.t.Fatal(err)
	}
	f.products[code] = p
	return p
}

func (f *fixture) consumableProduct(code, item string, amount int, price float64) *entities.Product {
	f.t.Helper()
	p := &entities.Product{Code: code + "_" + f.sfx, Name: code, Kind: entities.ProductConsumable, ItemType: &item, Amount: &amount, Price: price, Currency: "IDR", IsActive: true}
	if err := f.db.Create(p).Error; err != nil {
		f.t.Fatal(err)
	}
	f.products[code] = p
	return p
}

func (f *fixture) user(name string) *entities.User {
	f.t.Helper()
	email := fmt.Sprintf("%s-%s@example.test", name, uuid.NewString()[:8])
	u := &entities.User{
		Email: &email, FullName: name, Status: entities.UserStatusActive,
		DateOfBirth: time.Date(1995, 1, 1, 0, 0, 0, 0, time.UTC), LastActiveAt: time.Now(),
	}
	u.ID = uuid.New()
	if err := impl.NewUserRepo(f.db).CreateWithRelations(u); err != nil {
		f.t.Fatalf("create user %s: %v", name, err)
	}
	return u
}

// order creates a web order for a product (by fixture code) with QRIS.
func (f *fixture) order(u *entities.User, product string) *entities.Order {
	f.t.Helper()
	o, err := f.svc.CreateOrder(context.Background(), u.ID, f.products[product].Code, f.qris.Code, entities.PlatformWeb)
	if err != nil {
		f.t.Fatalf("create order: %v", err)
	}
	return o
}

func signed() http.Header {
	h := http.Header{}
	h.Set(signatureHeader, "valid")
	return h
}

func body(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}

// notify sends a gateway notification about an order; it must be taken.
func (f *fixture) notify(eventID string, o *entities.Order, status entities.OrderStatus, amount *float64) {
	f.t.Helper()
	err := f.svc.HandleWebhook(context.Background(), f.gw.code, signed(), body(fakeNotification{ID: eventID, Ref: *o.ProviderRef, Status: string(status), Amount: amount}))
	if err != nil {
		f.t.Fatalf("notification %s: %v", eventID, err)
	}
}

// storeEvent sends a store event; it must be taken.
func (f *fixture) storeEvent(e fakeStoreEvent) {
	f.t.Helper()
	if err := f.svc.HandleWebhook(context.Background(), f.store.code, signed(), body(e)); err != nil {
		f.t.Fatalf("store event %s: %v", e.ID, err)
	}
}

func amount(v float64) *float64 { return &v }

func (f *fixture) reload(o *entities.Order) *entities.Order {
	f.t.Helper()
	var got entities.Order
	if err := f.db.First(&got, "id = ?", o.ID).Error; err != nil {
		f.t.Fatal(err)
	}
	return &got
}

func (f *fixture) subscription(u *entities.User) *entities.UserSubscription {
	f.t.Helper()
	var sub entities.UserSubscription
	if err := f.db.Where("user_id = ?", u.ID).First(&sub).Error; err != nil {
		return nil
	}
	return &sub
}

func (f *fixture) balance(u *entities.User, item string) int {
	f.t.Helper()
	var n int
	f.db.Model(&entities.UserConsumable{}).Select("COALESCE(SUM(amount), 0)").Where("user_id = ? AND item_type = ?", u.ID, item).Scan(&n)
	return n
}

func (f *fixture) event(externalID string, provider *entities.PaymentProvider) *entities.PaymentEvent {
	f.t.Helper()
	var e entities.PaymentEvent
	if err := f.db.Where("provider_id = ? AND external_id = ?", provider.ID, externalID).First(&e).Error; err != nil {
		f.t.Fatalf("event %s: %v", externalID, err)
	}
	return &e
}

func (f *fixture) events(provider *entities.PaymentProvider) int64 {
	var n int64
	f.db.Model(&entities.PaymentEvent{}).Where("provider_id = ?", provider.ID).Count(&n)
	return n
}

// approx compares times stored by the database (microseconds).
func approx(a, b time.Time) bool {
	d := a.Sub(b)
	return d < time.Second && d > -time.Second
}
