package admindto

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

type PaymentProviderResponse struct {
	ID       uuid.UUID `json:"id"`
	Code     string    `json:"code" example:"midtrans"`
	Name     string    `json:"name"`
	Kind     string    `json:"kind" enums:"gateway,store"`
	IsActive bool      `json:"is_active"`
	// Configured: the server has the provider's credentials. A provider that
	// is not cannot be switched on.
	Configured    bool  `json:"configured"`
	ActiveMethods int64 `json:"active_methods"`
}

type SetPaymentProviderRequest struct {
	IsActive *bool `json:"is_active" binding:"required"`
}

// MethodSupportResponse is a provider supporting a method: an option of the
// method's provider dropdown.
type MethodSupportResponse struct {
	ProviderID   uuid.UUID `json:"provider_id"`
	ProviderCode string    `json:"provider_code"`
	ProviderName string    `json:"provider_name"`
	// ProviderActive and Configured must both hold for the method to be
	// switched on with this provider.
	ProviderActive  bool    `json:"provider_active"`
	Configured      bool    `json:"configured"`
	ProviderChannel string  `json:"provider_channel"`
	FeeFlat         float64 `json:"fee_flat"`
	FeePercent      float64 `json:"fee_percent"`
}

type PaymentMethodResponse struct {
	ID         uuid.UUID               `json:"id"`
	Code       string                  `json:"code" example:"qris"`
	Name       string                  `json:"name"`
	Group      string                  `json:"group" enums:"qris,ewallet,va,card,store"`
	Platforms  []string                `json:"platforms"`
	IsActive   bool                    `json:"is_active"`
	SortOrder  int                     `json:"sort_order"`
	ProviderID *uuid.UUID              `json:"provider_id"`
	Provider   string                  `json:"provider,omitempty"`
	IconURL    *string                 `json:"icon_url"`
	Supports   []MethodSupportResponse `json:"supports"`
	UpdatedAt  time.Time               `json:"updated_at"`
}

// SetProviderFeeRequest is what a provider charges for a method: a flat
// amount plus a percentage of the order (0 to below 100).
type SetProviderFeeRequest struct {
	FeeFlat    *float64 `json:"fee_flat" binding:"required" example:"4000"`
	FeePercent *float64 `json:"fee_percent" binding:"required" example:"0.7"`
}

// SetPaymentMethodIconRequest sets a method's icon: the id of a completed
// admin upload with purpose payment_method_icon, or null to remove it.
type SetPaymentMethodIconRequest struct {
	MediaID *uuid.UUID `json:"media_id"`
}

// SetPaymentMethodRequest picks the provider handling a method (one that
// supports it) and switches it on or off. An active method needs a provider
// that is active and configured.
type SetPaymentMethodRequest struct {
	ProviderID *uuid.UUID `json:"provider_id"`
	IsActive   *bool      `json:"is_active" binding:"required"`
}

type OrderResponse struct {
	ID               uuid.UUID                `json:"id"`
	Number           string                   `json:"number" example:"SWP-20261128-K7Q2MX"`
	UserID           uuid.UUID                `json:"user_id"`
	UserName         string                   `json:"user_name"`
	UserEmail        *string                  `json:"user_email"`
	ProductID        uuid.UUID                `json:"product_id"`
	Product          entities.ProductSnapshot `json:"product"`
	Amount           float64                  `json:"amount"`
	Currency         string                   `json:"currency"`
	Fee              *float64                 `json:"fee"`
	Net              *float64                 `json:"net"`
	Method           string                   `json:"method"`
	Provider         string                   `json:"provider"`
	Platform         string                   `json:"platform" enums:"web,ios,android"`
	Status           string                   `json:"status" enums:"pending,paid,failed,expired,canceled,refunded"`
	ProviderRef      *string                  `json:"provider_ref"`
	StoreOriginalRef *string                  `json:"store_original_ref"`
	IsRenewal        bool                     `json:"is_renewal"`
	Environment      string                   `json:"environment" enums:"sandbox,production"`
	ExpiresAt        *time.Time               `json:"expires_at"`
	PaidAt           *time.Time               `json:"paid_at"`
	RefundedAt       *time.Time               `json:"refunded_at"`
	FailureReason    *string                  `json:"failure_reason"`
	CreatedAt        time.Time                `json:"created_at"`
	// Credit: the upgraded pass's worth taken off the price (amount is what
	// was paid); CreditOrderID: the order of that pass; Days: an upgrade's
	// length from when it was paid (more than the product's when a credit
	// was converted).
	Credit        float64    `json:"credit"`
	CreditOrderID *uuid.UUID `json:"credit_order_id"`
	Days          *int       `json:"days"`
}

type PaymentEventResponse struct {
	ID          uuid.UUID       `json:"id"`
	ReceivedAt  time.Time       `json:"received_at"`
	ExternalID  string          `json:"external_id"`
	EventType   string          `json:"event_type"`
	Payload     json.RawMessage `json:"payload" swaggertype:"object"`
	ProcessedAt *time.Time      `json:"processed_at"`
	// Error says why the event changed nothing.
	Error *string `json:"error"`
}

type OrderDetailResponse struct {
	OrderResponse
	Checkout *entities.Checkout     `json:"checkout"`
	Events   []PaymentEventResponse `json:"events"`
}
