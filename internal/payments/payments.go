// Package payments takes payments for products, whoever the provider.
//
// Two kinds of provider plug in. A Gateway takes web payments: the app
// creates an order, the gateway charges it and later notifies us of the
// outcome. A Store is an app store, reached directly or through an
// aggregator: purchases and renewals happen in the store, which notifies us,
// and each one is recorded as an order here. Either way every purchase lands
// in the orders table, the one ledger reports read.
//
// Each payment method (QRIS, a bank's virtual account, the App Store...) is
// handled by exactly one provider, chosen by an admin among those supporting
// it. Adapters register in a Registry only when their credentials are
// configured; a provider without one cannot be switched on.
package payments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// Gateway is a web payment gateway.
type Gateway interface {
	// Code is the provider's code in payment_providers.
	Code() string
	// Charge asks the gateway to collect an order's amount through a channel.
	// It returns what the client needs to pay, the gateway's reference of the
	// transaction, and until when it can be paid.
	Charge(ctx context.Context, req ChargeRequest) (checkout entities.Checkout, providerRef string, expiresAt time.Time, err error)
	// ParseNotification reads a notification the gateway sent, after checking
	// it really comes from the gateway (ErrUnverified when not).
	ParseNotification(ctx context.Context, header http.Header, body []byte) (Notification, error)
	// Status asks the gateway where a transaction stands, for reconciling
	// orders whose notification never came.
	Status(ctx context.Context, providerRef string) (Notification, error)
}

// ChargeRequest is an order to charge.
type ChargeRequest struct {
	Order *entities.Order
	// Channel is the provider's own code for the method (provider_channel).
	Channel  string
	Customer Customer
}

// Customer is who pays, as gateways want to know.
type Customer struct {
	ID    uuid.UUID
	Name  string
	Email string
}

// Notification is what a gateway says about one of its transactions.
type Notification struct {
	// EventID identifies the notification, so a resent one is recognised.
	EventID     string
	ProviderRef string
	// Status is the transaction's status, in our terms.
	Status entities.OrderStatus
	// Amount is what was paid; Fee what the gateway keeps, when it says.
	Amount      *float64
	Fee         *float64
	Environment entities.PaymentEnvironment
	// Raw is the notification as received, stored for reference (JSON).
	Raw json.RawMessage
}

// Store is an app store, directly or through an aggregator.
type Store interface {
	// Code is the provider's code in payment_providers.
	Code() string
	// ParseNotification reads an event the store sent, after checking it
	// really comes from the store (ErrUnverified when not).
	ParseNotification(ctx context.Context, header http.Header, body []byte) (StoreEvent, error)
}

// StoreEventKind is what happened in a store.
type StoreEventKind string

const (
	StorePurchase       StoreEventKind = "purchase"
	StoreRenewal        StoreEventKind = "renewal"
	StoreCancellation   StoreEventKind = "cancellation"   // renewal turned off; access runs to the period end
	StoreUncancellation StoreEventKind = "uncancellation" // renewal turned back on
	StoreExpiration     StoreEventKind = "expiration"
	StoreRefund         StoreEventKind = "refund"
	StoreBillingIssue   StoreEventKind = "billing_issue"
	StoreProductChange  StoreEventKind = "product_change" // takes effect at the next renewal
	StoreOther          StoreEventKind = "other"
)

// StoreEvent is one thing a store reports.
type StoreEvent struct {
	// EventID identifies the event, so a resent one is recognised.
	EventID string
	Kind    StoreEventKind
	// AppUserID is our user id, which the app gives the store SDK.
	AppUserID string
	// Platform is the store's platform: ios for the App Store, android for
	// Google Play.
	Platform       entities.Platform
	StoreProductID string
	// TransactionID is this purchase or renewal; OriginalTransactionID the
	// first one of a subscription, the same across its renewals.
	TransactionID         string
	OriginalTransactionID string
	// Price and Currency are what the user paid, when the store says.
	Price    *float64
	Currency string
	// PeriodEnd is when the subscription period paid for ends.
	PeriodEnd   *time.Time
	Environment entities.PaymentEnvironment
	// Raw is the event as received, stored for reference (JSON).
	Raw json.RawMessage
}

// Errors of the app flows. Their messages are shown to the user.
var (
	ErrProductUnavailable = errors.New("this product isn't available")
	ErrMethodUnavailable  = errors.New("this payment method isn't available")
	// ErrStoreMethod: store purchases are made in the store, not ordered here.
	ErrStoreMethod      = errors.New("buy this in the app store")
	ErrPlatformRequired = errors.New("the client platform is required")
	ErrOrderNotFound    = errors.New("order not found")
	// ErrChargeFailed: the gateway did not take the order; the order is
	// marked failed.
	ErrChargeFailed = errors.New("the payment could not be started; try again or pick another method")
)

// Errors of webhooks.
var (
	ErrUnknownProvider = errors.New("unknown payment provider")
	// ErrUnverified is returned by adapters for a notification that is not
	// authentic or cannot be read.
	ErrUnverified = errors.New("the notification could not be verified")
)

// Errors of the admin rules on providers and methods.
var (
	ErrNotConfigured       = errors.New("this provider is not configured on the server")
	ErrProviderInactive    = errors.New("this provider is switched off")
	ErrProviderUnsupported = errors.New("this provider does not support this method")
	ErrProviderInUse       = errors.New("active payment methods use this provider; switch them to another provider or off first")
	ErrProviderRequired    = errors.New("an active method needs a provider")
	ErrNotFound            = errors.New("not found")
	ErrInvalidFee          = errors.New("a fee is a flat amount of zero or more and a percentage from 0 to below 100")
)
