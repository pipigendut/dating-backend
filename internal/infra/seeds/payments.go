package seeds

import (
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Payment providers and the methods they support. Methods start inactive:
// an admin turns one on once its provider's credentials are configured.
type seedMethod struct {
	code, name string
	group      entities.MethodGroup
	platforms  entities.Platforms
	provider   string
	channel    string // the provider's own code for the method
}

var (
	// Digital goods bought inside the iOS and Android apps go through their
	// stores' billing, so web payment methods are offered on the web.
	web = entities.Platforms{entities.PlatformWeb}

	seedProviders = []entities.PaymentProvider{
		{Code: "midtrans", Name: "Midtrans", Kind: entities.ProviderGateway},
		{Code: "revenuecat", Name: "RevenueCat", Kind: entities.ProviderStore},
	}

	seedMethods = []seedMethod{
		{"qris", "QRIS", entities.MethodGroupQRIS, web, "midtrans", "qris"},
		{"gopay", "GoPay", entities.MethodGroupEwallet, web, "midtrans", "gopay"},
		{"shopeepay", "ShopeePay", entities.MethodGroupEwallet, web, "midtrans", "shopeepay"},
		{"va_bca", "BCA Virtual Account", entities.MethodGroupVA, web, "midtrans", "bca"},
		{"va_bni", "BNI Virtual Account", entities.MethodGroupVA, web, "midtrans", "bni"},
		{"va_bri", "BRI Virtual Account", entities.MethodGroupVA, web, "midtrans", "bri"},
		{"va_permata", "Permata Virtual Account", entities.MethodGroupVA, web, "midtrans", "permata"},
		{"va_mandiri", "Mandiri Bill Payment", entities.MethodGroupVA, web, "midtrans", "echannel"},
		{"card", "Credit or Debit Card", entities.MethodGroupCard, web, "midtrans", "credit_card"},
		{"app_store", "App Store", entities.MethodGroupStore, entities.Platforms{entities.PlatformIOS}, "revenuecat", "app_store"},
		{"play_store", "Google Play", entities.MethodGroupStore, entities.Platforms{entities.PlatformAndroid}, "revenuecat", "play_store"},
	}
)

// SeedPayments creates the products, the payment providers and methods, and
// which provider supports which method. What exists is left alone: prices,
// activation and the provider handling each method belong to the dashboard.
// Run after SeedMasterData, which creates the plans.
func SeedPayments(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := seedProducts(tx); err != nil {
			return err
		}
		providers := map[string]uuid.UUID{}
		for _, p := range seedProviders {
			p.ID = uuid.New()
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "code"}}, DoNothing: true}).Create(&p).Error; err != nil {
				return err
			}
			var saved entities.PaymentProvider
			if err := tx.Select("id").Where("code = ?", p.Code).First(&saved).Error; err != nil {
				return err
			}
			providers[p.Code] = saved.ID
		}
		for i, m := range seedMethods {
			method := entities.PaymentMethod{Code: m.code, Name: m.name, MethodGroup: m.group, Platforms: m.platforms, SortOrder: (i + 1) * 10}
			method.ID = uuid.New()
			if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "code"}}, DoNothing: true}).Create(&method).Error; err != nil {
				return err
			}
			var saved entities.PaymentMethod
			if err := tx.Select("id").Where("code = ?", m.code).First(&saved).Error; err != nil {
				return err
			}
			methodID := saved.ID
			support := entities.ProviderMethod{ProviderID: providers[m.provider], MethodID: methodID, ProviderChannel: m.channel}
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&support).Error; err != nil {
				return err
			}
			// The provider is preselected (each method has one supporting
			// provider so far); switching the method on is left to an admin.
			if err := tx.Model(&entities.PaymentMethod{}).Where("id = ? AND provider_id IS NULL", methodID).
				Update("provider_id", providers[m.provider]).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func seedProducts(tx *gorm.DB) error {
	plusID := uuid.MustParse("d0000000-0000-0000-0000-000000000001")
	premiumID := uuid.MustParse("d0000000-0000-0000-0000-000000000002")
	ultimateID := uuid.MustParse("d0000000-0000-0000-0000-000000000003")
	ptr := func(n int) *int { return &n }
	str := func(s string) *string { return &s }
	subscription := func(code, name string, plan uuid.UUID, d int, price float64, sort int) entities.Product {
		return entities.Product{
			Code: code, Name: name, Kind: entities.ProductSubscription, PlanID: &plan, Days: ptr(d),
			Price: price, Currency: "IDR", AppleProductID: str(code), GoogleProductID: str(code), IsActive: true, SortOrder: sort,
		}
	}
	consumable := func(code, name, item string, amount int, price float64, sort int) entities.Product {
		return entities.Product{
			Code: code, Name: name, Kind: entities.ProductConsumable, ItemType: str(item), Amount: ptr(amount),
			Price: price, Currency: "IDR", IsActive: true, SortOrder: sort,
		}
	}
	products := []entities.Product{
		subscription("plus_1m", "Plus, 1 month", plusID, 30, 10000, 10),
		subscription("plus_1y", "Plus, 1 year", plusID, 365, 120000, 20),
		subscription("premium_1m", "Premium, 1 month", premiumID, 30, 20000, 30),
		subscription("premium_1y", "Premium, 1 year", premiumID, 365, 240000, 40),
		subscription("ultimate_1m", "Ultimate, 1 month", ultimateID, 30, 30000, 50),
		subscription("ultimate_1y", "Ultimate, 1 year", ultimateID, 365, 360000, 60),
		consumable("boost_1", "1 Boost", "boost", 1, 5000, 110),
		consumable("boost_5", "5 Boosts", "boost", 5, 25000, 120),
		consumable("boost_15", "15 Boosts", "boost", 15, 75000, 130),
		consumable("crush_3", "3 Crushes", "crush", 3, 15000, 210),
		consumable("crush_15", "15 Crushes", "crush", 15, 75000, 220),
		consumable("crush_30", "30 Crushes", "crush", 30, 150000, 230),
	}
	for i := range products {
		products[i].ID = uuid.New()
		if err := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "code"}}, DoNothing: true}).Create(&products[i]).Error; err != nil {
			return err
		}
	}
	return nil
}
