package entities

import (
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ProductKind is what a product sells.
type ProductKind string

const (
	// ProductSubscription: Days of a plan.
	ProductSubscription ProductKind = "subscription"
	// ProductConsumable: an Amount of boosts or crushes.
	ProductConsumable ProductKind = "consumable"
)

// Product is something for sale and how it is sold: a plan for a number of
// days, or a number of boosts or crushes, at a price. On the web it is a
// one-time pass; in the stores it is the store product AppleProductID or
// GoogleProductID names, which may renew.
type Product struct {
	BaseModel
	Code            string      `gorm:"type:varchar(64);not null"`
	Name            string      `gorm:"not null"`
	Kind            ProductKind `gorm:"type:varchar(20);not null"`
	PlanID          *uuid.UUID  `gorm:"type:uuid"`
	Days            *int
	ItemType        *string `gorm:"type:varchar(20)"`
	Amount          *int
	Price           float64 `gorm:"type:numeric(14,2);not null"`
	Currency        string  `gorm:"type:char(3);not null"`
	AppleProductID  *string `gorm:"type:varchar(255)"`
	GoogleProductID *string `gorm:"type:varchar(255)"`
	IsActive        bool    `gorm:"not null"`
	SortOrder       int     `gorm:"not null"`

	Plan *SubscriptionPlan `gorm:"foreignKey:PlanID"`
}

// StoreProductID is the product's id in the store of a platform, if any.
func (p *Product) StoreProductID(platform Platform) *string {
	switch platform {
	case PlatformIOS:
		return p.AppleProductID
	case PlatformAndroid:
		return p.GoogleProductID
	}
	return nil
}

// ProviderKind is how a provider takes payments.
type ProviderKind string

const (
	// ProviderGateway: a web payment gateway; the app creates an order and
	// sends the user to pay it.
	ProviderGateway ProviderKind = "gateway"
	// ProviderStore: an app store, directly or through an aggregator; the
	// purchase happens in the store and is reported to us.
	ProviderStore ProviderKind = "store"
)

// PaymentProvider is a company that takes payments for us.
type PaymentProvider struct {
	BaseModel
	Code     string       `gorm:"type:varchar(32);not null"`
	Name     string       `gorm:"not null"`
	Kind     ProviderKind `gorm:"type:varchar(10);not null"`
	IsActive bool         `gorm:"not null"`
}

// MethodGroup groups payment methods for display.
type MethodGroup string

const (
	MethodGroupQRIS    MethodGroup = "qris"
	MethodGroupEwallet MethodGroup = "ewallet"
	MethodGroupVA      MethodGroup = "va"
	MethodGroupCard    MethodGroup = "card"
	MethodGroupStore   MethodGroup = "store"
)

// PaymentMethod is a way to pay (QRIS, a virtual account of a bank, the App
// Store...). ProviderID is the one provider handling it; it must be one that
// supports it (a ProviderMethod).
type PaymentMethod struct {
	BaseModel
	Code        string      `gorm:"type:varchar(32);not null"`
	Name        string      `gorm:"not null"`
	MethodGroup MethodGroup `gorm:"type:varchar(10);not null"`
	Platforms   Platforms   `gorm:"type:text[];not null"`
	IsActive    bool        `gorm:"not null"`
	SortOrder   int         `gorm:"not null"`
	ProviderID  *uuid.UUID  `gorm:"type:uuid"`
	// IconMediaID is the method's icon, uploaded by an admin.
	IconMediaID *uuid.UUID `gorm:"type:uuid"`

	Provider *PaymentProvider `gorm:"foreignKey:ProviderID"`
	Icon     *Media           `gorm:"foreignKey:IconMediaID"`
}

// OfferedOn reports whether the method can be offered on a platform.
func (m *PaymentMethod) OfferedOn(p Platform) bool {
	for _, q := range m.Platforms {
		if q == p {
			return true
		}
	}
	return false
}

// ProviderMethod is a provider's support of a method: under which code of its
// own (ProviderChannel), and at what fee.
type ProviderMethod struct {
	ProviderID      uuid.UUID `gorm:"type:uuid;primaryKey"`
	MethodID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	ProviderChannel string    `gorm:"not null"`
	FeeFlat         float64   `gorm:"type:numeric(14,2);not null"`
	FeePercent      float64   `gorm:"type:numeric(5,2);not null"`

	Provider *PaymentProvider `gorm:"foreignKey:ProviderID"`
}

// Fee is what the provider charges on amount.
func (pm *ProviderMethod) Fee(amount float64) float64 {
	return RoundMoney(pm.FeeFlat + amount*pm.FeePercent/100)
}

// OrderStatus is where an order stands.
type OrderStatus string

const (
	OrderPending  OrderStatus = "pending"
	OrderPaid     OrderStatus = "paid"
	OrderFailed   OrderStatus = "failed"
	OrderExpired  OrderStatus = "expired"
	OrderCanceled OrderStatus = "canceled"
	OrderRefunded OrderStatus = "refunded"
)

// OrderStatuses lists every status, for filters.
var OrderStatuses = []OrderStatus{OrderPending, OrderPaid, OrderFailed, OrderExpired, OrderCanceled, OrderRefunded}

// CanBecome reports whether an order may move from s to next: a pending one
// is settled once, and only a paid one can be refunded.
func (s OrderStatus) CanBecome(next OrderStatus) bool {
	switch s {
	case OrderPending:
		return next == OrderPaid || next == OrderFailed || next == OrderExpired || next == OrderCanceled
	case OrderPaid:
		return next == OrderRefunded
	}
	return false
}

// PaymentEnvironment is whether money really moved.
type PaymentEnvironment string

const (
	EnvSandbox    PaymentEnvironment = "sandbox"
	EnvProduction PaymentEnvironment = "production"
)

// ProductSnapshot is what an order bought, as the product was then.
type ProductSnapshot struct {
	Code     string      `json:"code"`
	Name     string      `json:"name"`
	Kind     ProductKind `json:"kind"`
	PlanName string      `json:"plan_name,omitempty"`
	Days     int         `json:"days,omitempty"`
	ItemType string      `json:"item_type,omitempty"`
	Amount   int         `json:"amount,omitempty"`
}

// Checkout is what the client needs to pay a gateway order. Which fields are
// set depends on the method.
type Checkout struct {
	RedirectURL string `json:"redirect_url,omitempty"`
	QRString    string `json:"qr_string,omitempty"`
	QRImageURL  string `json:"qr_image_url,omitempty"`
	VANumber    string `json:"va_number,omitempty"`
	Bank        string `json:"bank,omitempty"`
	// BillerCode and BillKey pay a Mandiri bill.
	BillerCode string `json:"biller_code,omitempty"`
	BillKey    string `json:"bill_key,omitempty"`
	Deeplink   string `json:"deeplink,omitempty"`
}

// Order is one purchase, from any channel: a web gateway order the user pays
// after creating it, or a store purchase or renewal reported by the store.
type Order struct {
	BaseModel
	Number           string             `gorm:"type:varchar(32);not null"`
	UserID           uuid.UUID          `gorm:"type:uuid;not null"`
	ProductID        uuid.UUID          `gorm:"type:uuid;not null"`
	Product          ProductSnapshot    `gorm:"serializer:json;type:jsonb;not null"`
	Amount           float64            `gorm:"type:numeric(14,2);not null"`
	Currency         string             `gorm:"type:char(3);not null"`
	Fee              *float64           `gorm:"type:numeric(14,2)"`
	Net              *float64           `gorm:"type:numeric(14,2)"`
	MethodID         uuid.UUID          `gorm:"type:uuid;not null"`
	ProviderID       uuid.UUID          `gorm:"type:uuid;not null"`
	Platform         Platform           `gorm:"type:varchar(10);not null"`
	Status           OrderStatus        `gorm:"type:varchar(10);not null"`
	ProviderRef      *string            `gorm:"type:varchar(255)"`
	Checkout         *Checkout          `gorm:"serializer:json;type:jsonb"`
	StoreOriginalRef *string            `gorm:"type:varchar(255)"`
	IsRenewal        bool               `gorm:"not null"`
	Environment      PaymentEnvironment `gorm:"type:varchar(10);not null"`
	ExpiresAt        *time.Time
	PaidAt           *time.Time
	RefundedAt       *time.Time
	FailureReason    *string
	// Credit is the value of the subscription this order upgraded, taken off
	// its price (Amount is what is left to pay); CreditOrderID the order that
	// subscription came from.
	Credit        float64    `gorm:"type:numeric(14,2);not null;default:0"`
	CreditOrderID *uuid.UUID `gorm:"type:uuid"`
	// Days, when set, is an upgrade: the plan runs from when it is paid for
	// this many days, replacing the subscription it upgrades. It differs from
	// the product's days when a larger credit was converted into days.
	Days *int

	Method   *PaymentMethod   `gorm:"foreignKey:MethodID"`
	Provider *PaymentProvider `gorm:"foreignKey:ProviderID"`
	User     *User            `gorm:"foreignKey:UserID"`
}

// PaymentEvent is a notification a provider sent, as received, and what came
// of it: Error says why it changed nothing, when it did not.
type PaymentEvent struct {
	ID          uuid.UUID       `gorm:"type:uuid;primaryKey"`
	ReceivedAt  time.Time       `gorm:"not null"`
	ProviderID  uuid.UUID       `gorm:"type:uuid;not null"`
	ExternalID  string          `gorm:"type:varchar(255);not null"`
	OrderID     *uuid.UUID      `gorm:"type:uuid"`
	EventType   string          `gorm:"type:varchar(64);not null"`
	Payload     json.RawMessage `gorm:"type:jsonb;not null" swaggertype:"object"`
	ProcessedAt *time.Time
	Error       *string
}

// RoundMoney rounds to cents, as amounts are stored.
func RoundMoney(v float64) float64 {
	return float64(Cents(v)) / 100
}

// Cents is an amount in hundredths, for comparing amounts exactly.
func Cents(v float64) int64 {
	if v < 0 {
		return -int64(-v*100 + 0.5)
	}
	return int64(v*100 + 0.5)
}

// Platforms is a set of platforms, stored as a text[].
type Platforms []Platform

func (p Platforms) Value() (driver.Value, error) {
	parts := make([]string, len(p))
	for i, v := range p {
		parts[i] = string(v)
	}
	return "{" + strings.Join(parts, ",") + "}", nil
}

func (p *Platforms) Scan(src any) error {
	var s string
	switch v := src.(type) {
	case string:
		s = v
	case []byte:
		s = string(v)
	default:
		return fmt.Errorf("platforms: cannot scan %T", src)
	}
	s = strings.TrimSuffix(strings.TrimPrefix(s, "{"), "}")
	*p = Platforms{}
	if s == "" {
		return nil
	}
	for _, part := range strings.Split(s, ",") {
		*p = append(*p, Platform(strings.Trim(part, `"`)))
	}
	return nil
}
