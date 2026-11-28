package seeds

import (
	"testing"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/testdb"
)

func TestSeedPayments(t *testing.T) {
	tx := testdb.Open(t).Begin()
	defer tx.Rollback()
	if err := SeedMasterData(tx); err != nil {
		t.Fatal(err)
	}
	// Twice: seeding again leaves what exists alone.
	for range 2 {
		if err := SeedPayments(tx); err != nil {
			t.Fatal(err)
		}
	}
	// What an admin changes survives re-seeding.
	tx.Model(&entities.Product{}).Where("code = 'premium_1m'").Update("price", 25000)
	if err := SeedPayments(tx); err != nil {
		t.Fatal(err)
	}

	var products []entities.Product
	tx.Preload("Plan").Order("sort_order").Find(&products)
	if len(products) != 12 {
		t.Fatalf("%d products, want 12", len(products))
	}
	byCode := map[string]entities.Product{}
	for _, p := range products {
		byCode[p.Code] = p
	}
	if p := byCode["premium_1m"]; p.Price != 25000 || p.Plan == nil || p.Plan.Name != "Premium" || *p.Days != 30 || *p.AppleProductID != "premium_1m" {
		t.Errorf("premium_1m %+v", p)
	}
	if p := byCode["ultimate_1y"]; p.Price != 360000 || *p.Days != 365 || p.Currency != "IDR" {
		t.Errorf("ultimate_1y %+v", p)
	}
	if p := byCode["crush_15"]; p.Price != 75000 || *p.ItemType != "crush" || *p.Amount != 15 || p.AppleProductID != nil {
		t.Errorf("crush_15 %+v", p)
	}

	var methods []entities.PaymentMethod
	tx.Preload("Provider").Find(&methods)
	if len(methods) != 11 {
		t.Fatalf("%d methods, want 11", len(methods))
	}
	for _, m := range methods {
		if m.IsActive || m.Provider == nil {
			t.Errorf("method %s: active %v, provider %v; want inactive with its provider preselected", m.Code, m.IsActive, m.Provider)
			continue
		}
		wantProvider, wantPlatforms := "midtrans", "web"
		switch m.Code {
		case "app_store":
			wantProvider, wantPlatforms = "revenuecat", "ios"
		case "play_store":
			wantProvider, wantPlatforms = "revenuecat", "android"
		}
		if m.Provider.Code != wantProvider || len(m.Platforms) != 1 || string(m.Platforms[0]) != wantPlatforms {
			t.Errorf("method %s: provider %s on %v", m.Code, m.Provider.Code, m.Platforms)
		}
	}
	var channel string
	tx.Raw(`SELECT pm.provider_channel FROM provider_methods pm JOIN payment_methods m ON m.id = pm.method_id WHERE m.code = 'va_mandiri'`).Scan(&channel)
	if channel != "echannel" {
		t.Errorf("va_mandiri channel %q", channel)
	}
	var activeProviders int64
	tx.Model(&entities.PaymentProvider{}).Where("is_active").Count(&activeProviders)
	if activeProviders != 0 {
		t.Errorf("%d providers seeded active", activeProviders)
	}
}
