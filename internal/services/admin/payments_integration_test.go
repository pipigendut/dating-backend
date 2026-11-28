package adminsvc

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/payments"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// stubGateway stands for a configured adapter; the switching rules only ask
// whether one is registered.
type stubGateway struct{ code string }

func (g stubGateway) Code() string { return g.code }
func (stubGateway) Charge(context.Context, payments.ChargeRequest) (entities.Checkout, string, time.Time, error) {
	return entities.Checkout{}, "", time.Time{}, errors.New("not used")
}
func (stubGateway) ParseNotification(context.Context, http.Header, []byte) (payments.Notification, error) {
	return payments.Notification{}, errors.New("not used")
}
func (stubGateway) Status(context.Context, string) (payments.Notification, error) {
	return payments.Notification{}, errors.New("not used")
}

func TestAdminPaymentSwitching(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	sfx := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	reg := payments.NewRegistry()
	reg.AddGateway(stubGateway{"midtrans_" + sfx}, entities.EnvSandbox)
	reg.AddGateway(stubGateway{"xendit_" + sfx}, entities.EnvSandbox)
	svc := NewPaymentService(payments.NewService(f.db, reg), &fakeMediaStore{f: f, deleted: map[uuid.UUID]bool{}}, NewAuditor(impl.NewAuditRepository(f.db)))
	admin := f.actorFor(f.admin(f.role(false, rbac.PaymentsView, rbac.PaymentsManage)))

	provider := func(code string) *entities.PaymentProvider {
		p := &entities.PaymentProvider{Code: code + "_" + sfx, Name: code, Kind: entities.ProviderGateway}
		if err := f.db.Create(p).Error; err != nil {
			t.Fatal(err)
		}
		return p
	}
	midtrans, xendit, unconfigured := provider("midtrans"), provider("xendit"), provider("doku")
	qris := &entities.PaymentMethod{Code: "qris_" + sfx, Name: "QRIS", MethodGroup: entities.MethodGroupQRIS, Platforms: entities.Platforms{entities.PlatformWeb}}
	gopay := &entities.PaymentMethod{Code: "gopay_" + sfx, Name: "GoPay", MethodGroup: entities.MethodGroupEwallet, Platforms: entities.Platforms{entities.PlatformWeb}}
	f.db.Create(qris)
	f.db.Create(gopay)
	for _, pm := range []entities.ProviderMethod{
		{ProviderID: midtrans.ID, MethodID: qris.ID, ProviderChannel: "qris"},
		{ProviderID: xendit.ID, MethodID: qris.ID, ProviderChannel: "QRIS"},
		{ProviderID: unconfigured.ID, MethodID: qris.ID, ProviderChannel: "QRIS"},
		{ProviderID: midtrans.ID, MethodID: gopay.ID, ProviderChannel: "gopay"},
	} {
		if err := f.db.Create(&pm).Error; err != nil {
			t.Fatal(err)
		}
	}

	// Providers: on only when configured.
	if _, err := svc.SetProviderActive(ctx, admin, unconfigured.ID, true); !errors.Is(err, ErrConflict) || !errors.Is(err, payments.ErrNotConfigured) {
		t.Fatalf("switching on an unconfigured provider: %v", err)
	}
	providers, err := svc.Providers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range providers {
		if p.ID == unconfigured.ID && p.Configured || p.ID == midtrans.ID && !p.Configured {
			t.Errorf("provider %s configured = %v", p.Code, p.Configured)
		}
	}

	// Methods: the provider must support the method, be active and configured.
	on := func(m *entities.PaymentMethod, p *entities.PaymentProvider) error {
		_, err := svc.SetMethod(ctx, admin, m.ID, &p.ID, true)
		return err
	}
	if err := on(qris, midtrans); !errors.Is(err, ErrConflict) || !errors.Is(err, payments.ErrProviderInactive) {
		t.Fatalf("a method on an inactive provider: %v", err)
	}
	for _, p := range []*entities.PaymentProvider{midtrans, xendit} {
		if _, err := svc.SetProviderActive(ctx, admin, p.ID, true); err != nil {
			t.Fatal(err)
		}
	}
	if err := on(gopay, xendit); !errors.Is(err, ErrValidation) || !errors.Is(err, payments.ErrProviderUnsupported) {
		t.Fatalf("a method on a provider that does not support it: %v", err)
	}
	if err := on(qris, unconfigured); !errors.Is(err, ErrConflict) {
		t.Fatalf("a method on an unconfigured provider: %v", err)
	}
	if _, err := svc.SetMethod(ctx, admin, qris.ID, nil, true); !errors.Is(err, ErrValidation) {
		t.Fatalf("an active method without a provider: %v", err)
	}
	if _, err := svc.SetMethod(ctx, admin, uuid.New(), &midtrans.ID, true); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown method: %v", err)
	}

	// The dropdown: QRIS on Midtrans, then switched to Xendit.
	if err := on(qris, midtrans); err != nil {
		t.Fatal(err)
	}
	m, err := svc.SetMethod(ctx, admin, qris.ID, &xendit.ID, true)
	if err != nil {
		t.Fatal(err)
	}
	if m.Provider == nil || m.Provider.ID != xendit.ID || !m.IsActive {
		t.Fatalf("method %+v", m)
	}

	// A provider in use stays on; once its methods move, it can go off.
	if _, err := svc.SetProviderActive(ctx, admin, xendit.ID, false); !errors.Is(err, ErrConflict) || !errors.Is(err, payments.ErrProviderInUse) {
		t.Fatalf("switching off a provider in use: %v", err)
	}
	if err := on(qris, midtrans); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SetProviderActive(ctx, admin, xendit.ID, false); err != nil {
		t.Fatalf("switching off a provider no longer in use: %v", err)
	}

	methods, err := svc.Methods(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, mi := range methods {
		if mi.ID == qris.ID && len(mi.Supports) != 3 {
			t.Errorf("QRIS lists %d supporting providers, want 3", len(mi.Supports))
		}
	}

	// Every change is audited.
	if n := f.auditCount(ActionPaymentMethodUpdate, qris.ID.String()); n != 3 {
		t.Errorf("%d method audit entries, want 3", n)
	}
	if n := f.auditCount(ActionPaymentProviderUpdate, xendit.ID.String()); n != 2 {
		t.Errorf("%d provider audit entries, want 2", n)
	}
}

func TestAdminProducts(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc := NewCatalogService(impl.NewCatalogRepository(f.db), impl.NewBackofficeRepository(f.db), NewAuditor(impl.NewAuditRepository(f.db)))
	admin := f.actorFor(f.admin(f.role(false, rbac.SubscriptionsView, rbac.SubscriptionsManage)))
	plan := f.plan()
	sfx := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	valid := func() SaveProductInput {
		return SaveProductInput{
			Code: " Premium_1M_" + sfx + " ", Name: "Premium, 1 month", Kind: entities.ProductSubscription, PlanID: &plan.ID, Days: 30,
			Price: 20000, AppleProductID: "apple_" + sfx, IsActive: true,
		}
	}
	for name, mutate := range map[string]func(*SaveProductInput){
		"a bad code":       func(in *SaveProductInput) { in.Code = "premium 1m" },
		"no name":          func(in *SaveProductInput) { in.Name = " " },
		"a negative price": func(in *SaveProductInput) { in.Price = -1 },
		"a bad currency":   func(in *SaveProductInput) { in.Currency = "rupiah" },
		"no plan":          func(in *SaveProductInput) { in.PlanID = nil },
		"zero days":        func(in *SaveProductInput) { in.Days = 0 },
		"an unknown kind":  func(in *SaveProductInput) { in.Kind = "bundle" },
		"a consumable of unknown item": func(in *SaveProductInput) {
			in.Kind, in.ItemType, in.Amount = entities.ProductConsumable, "superlike", 5
		},
	} {
		in := valid()
		mutate(&in)
		if _, err := svc.CreateProduct(ctx, admin, in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}

	p, err := svc.CreateProduct(ctx, admin, valid())
	if err != nil {
		t.Fatal(err)
	}
	if p.Code != "premium_1m_"+sfx || p.Currency != "IDR" || p.Plan == nil || p.GoogleProductID != nil || *p.AppleProductID != "apple_"+sfx {
		t.Fatalf("product %+v", p)
	}
	if _, err := svc.CreateProduct(ctx, admin, valid()); !errors.Is(err, ErrConflict) {
		t.Fatalf("a duplicate code: %v", err)
	}

	// Its price and name change; its code and kind stay as created.
	in := valid()
	in.Name, in.Price, in.Days = "Premium, 31 days", 21000, 31
	if p, err = svc.UpdateProduct(ctx, admin, p.ID, in); err != nil || p.Price != 21000 || *p.Days != 31 {
		t.Fatalf("update: %v %+v", err, p)
	}
	recode := valid()
	recode.Code = "premium_new_" + sfx
	rekind := valid()
	rekind.Kind, rekind.PlanID, rekind.Days, rekind.ItemType, rekind.Amount = entities.ProductConsumable, nil, 0, "crush", 15
	for name, in := range map[string]SaveProductInput{"a new code": recode, "a new kind": rekind} {
		if _, err := svc.UpdateProduct(ctx, admin, p.ID, in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}

	// Bought once, it stays in the ledger: switched off, not deleted.
	user := &entities.User{FullName: "buyer", Status: entities.UserStatusActive}
	user.ID = uuid.New()
	if err := impl.NewUserRepo(f.db).CreateWithRelations(user); err != nil {
		t.Fatal(err)
	}
	prov := &entities.PaymentProvider{Code: "p_" + sfx, Name: "p", Kind: entities.ProviderGateway}
	method := &entities.PaymentMethod{Code: "m_" + sfx, Name: "m", MethodGroup: entities.MethodGroupQRIS, Platforms: entities.Platforms{entities.PlatformWeb}}
	f.db.Create(prov)
	f.db.Create(method)
	f.db.Create(&entities.ProviderMethod{ProviderID: prov.ID, MethodID: method.ID, ProviderChannel: "qris"})
	order := &entities.Order{
		Number: "SWP-T-" + sfx, UserID: user.ID, ProductID: p.ID, Product: entities.ProductSnapshot{Code: p.Code}, Amount: 1, Currency: "IDR",
		MethodID: method.ID, ProviderID: prov.ID, Platform: entities.PlatformWeb, Status: entities.OrderPending, Environment: entities.EnvSandbox,
	}
	if err := f.db.Omit("Method", "Provider").Create(order).Error; err != nil {
		t.Fatal(err)
	}
	if err := svc.DeleteProduct(ctx, admin, p.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("deleting a product with orders: %v", err)
	}
	// The order list names the buyer.
	listed, _, err := payments.NewService(f.db, payments.NewRegistry()).AdminOrders(ctx, payments.OrderFilter{UserID: &user.ID}, repository.Page{Number: 1, Size: 10})
	if err != nil || len(listed) != 1 || listed[0].User == nil || listed[0].User.FullName != "buyer" {
		t.Fatalf("orders of the buyer: %v %+v", err, listed)
	}
	f.db.Delete(order)
	if err := svc.DeleteProduct(ctx, admin, p.ID); err != nil {
		t.Fatal(err)
	}
	if n := f.auditCount(ActionProductSave, p.ID.String()); n != 2 {
		t.Errorf("%d product audit entries, want 2", n)
	}
	if n := f.auditCount(ActionProductDelete, p.ID.String()); n != 1 {
		t.Errorf("%d delete audit entries, want 1", n)
	}
}

// An admin uploads a method's icon; replacing or removing it deletes the old
// one, and only an upload for payment method icons is taken.
func TestAdminPaymentMethodIcon(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	sfx := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	media := &fakeMediaStore{f: f, deleted: map[uuid.UUID]bool{}}
	svc := NewPaymentService(payments.NewService(f.db, payments.NewRegistry()), media, NewAuditor(impl.NewAuditRepository(f.db)))
	admin := f.actorFor(f.admin(f.role(false, rbac.PaymentsView, rbac.PaymentsManage)))
	bca := &entities.PaymentMethod{Code: "va_bca_" + sfx, Name: "BCA", MethodGroup: entities.MethodGroupVA, Platforms: entities.Platforms{entities.PlatformWeb}}
	if err := f.db.Create(bca).Error; err != nil {
		t.Fatal(err)
	}
	iconOf := func() (*uuid.UUID, string) {
		t.Helper()
		views, err := svc.Methods(ctx)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range views {
			if v.ID == bca.ID {
				return v.IconMediaID, v.IconURL
			}
		}
		t.Fatal("the method is not listed")
		return nil, ""
	}

	cover := f.uploaded(entities.MediaPurposeEventCover)
	if err := svc.SetMethodIcon(ctx, admin, bca.ID, &cover); !errors.Is(err, ErrValidation) {
		t.Fatalf("an event cover as icon: %v", err)
	}

	first := f.uploaded(entities.MediaPurposePaymentMethodIcon)
	if err := svc.SetMethodIcon(ctx, admin, bca.ID, &first); err != nil {
		t.Fatal(err)
	}
	if id, url := iconOf(); id == nil || *id != first || url != "https://cdn.example.test/"+first.String() {
		t.Fatalf("icon = %v %q", id, url)
	}

	second := f.uploaded(entities.MediaPurposePaymentMethodIcon)
	if err := svc.SetMethodIcon(ctx, admin, bca.ID, &second); err != nil {
		t.Fatal(err)
	}
	if id, _ := iconOf(); *id != second || !media.deleted[first] || media.deleted[second] {
		t.Fatalf("after replacing: icon %v, deleted %v", id, media.deleted)
	}

	if err := svc.SetMethodIcon(ctx, admin, bca.ID, nil); err != nil {
		t.Fatal(err)
	}
	if id, url := iconOf(); id != nil || url != "" || !media.deleted[second] {
		t.Fatalf("after removing: icon %v %q, deleted %v", id, url, media.deleted)
	}

	if err := svc.SetMethodIcon(ctx, admin, uuid.New(), nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown method: %v", err)
	}
	if n := f.auditCount(ActionPaymentMethodUpdate, bca.ID.String()); n != 3 {
		t.Fatalf("audited %d icon changes, want 3", n)
	}
}

// Admins set what a provider charges for a method it supports.
func TestAdminProviderFee(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	sfx := strings.ReplaceAll(uuid.NewString(), "-", "")[:8]
	svc := NewPaymentService(payments.NewService(f.db, payments.NewRegistry()), &fakeMediaStore{f: f, deleted: map[uuid.UUID]bool{}}, NewAuditor(impl.NewAuditRepository(f.db)))
	admin := f.actorFor(f.admin(f.role(false, rbac.PaymentsView, rbac.PaymentsManage)))
	prov := &entities.PaymentProvider{Code: "fee_" + sfx, Name: "Fee", Kind: entities.ProviderGateway}
	other := &entities.PaymentProvider{Code: "other_" + sfx, Name: "Other", Kind: entities.ProviderGateway}
	va := &entities.PaymentMethod{Code: "va_" + sfx, Name: "VA", MethodGroup: entities.MethodGroupVA, Platforms: entities.Platforms{entities.PlatformWeb}}
	for _, row := range []any{prov, other, va} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := f.db.Create(&entities.ProviderMethod{ProviderID: prov.ID, MethodID: va.ID, ProviderChannel: "bca"}).Error; err != nil {
		t.Fatal(err)
	}

	if err := svc.SetProviderFee(ctx, admin, va.ID, prov.ID, 4000, 0.7); err != nil {
		t.Fatal(err)
	}
	views, err := svc.Methods(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range views {
		if v.ID == va.ID && (len(v.Supports) != 1 || v.Supports[0].FeeFlat != 4000 || v.Supports[0].FeePercent != 0.7) {
			t.Fatalf("supports = %+v", v.Supports)
		}
	}
	for name, fee := range map[string][2]float64{"a negative amount": {-1, 0}, "100%": {0, 100}, "a negative percentage": {0, -0.5}} {
		if err := svc.SetProviderFee(ctx, admin, va.ID, prov.ID, fee[0], fee[1]); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}
	if err := svc.SetProviderFee(ctx, admin, va.ID, other.ID, 1, 1); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a provider that does not support the method: %v", err)
	}
	if n := f.auditCount(ActionPaymentMethodUpdate, va.ID.String()); n != 1 {
		t.Errorf("%d audit entries, want 1", n)
	}
}
