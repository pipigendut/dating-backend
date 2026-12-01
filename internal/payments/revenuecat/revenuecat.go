// Package revenuecat reads App Store and Google Play purchases through
// RevenueCat's webhooks. The app identifies the user to the RevenueCat SDK
// with our user id, so events name our users.
package revenuecat

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/payments"
)

// Code is the provider's code in payment_providers.
const Code = "revenuecat"

// Store reads RevenueCat webhooks.
type Store struct {
	// authorization is the Authorization header value set on the webhook in
	// the RevenueCat dashboard; every webhook carries it.
	authorization string
}

func New(authorization string) (*Store, error) {
	if authorization == "" {
		return nil, errors.New("revenuecat: the webhook authorization value is required")
	}
	return &Store{authorization: authorization}, nil
}

func (s *Store) Code() string { return Code }

type webhook struct {
	Event event `json:"event"`
}

type event struct {
	ID                       string   `json:"id"`
	Type                     string   `json:"type"`
	AppUserID                string   `json:"app_user_id"`
	ProductID                string   `json:"product_id"`
	Store                    string   `json:"store"`
	Environment              string   `json:"environment"`
	TransactionID            string   `json:"transaction_id"`
	OriginalTransactionID    string   `json:"original_transaction_id"`
	PriceInPurchasedCurrency *float64 `json:"price_in_purchased_currency"`
	Currency                 *string  `json:"currency"`
	ExpirationAtMs           *int64   `json:"expiration_at_ms"`
	CancelReason             *string  `json:"cancel_reason"`
}

func (s *Store) ParseNotification(_ context.Context, header http.Header, body []byte) (payments.StoreEvent, error) {
	if subtle.ConstantTimeCompare([]byte(header.Get("Authorization")), []byte(s.authorization)) != 1 {
		return payments.StoreEvent{}, errors.New("revenuecat: wrong authorization")
	}
	var w webhook
	if err := json.Unmarshal(body, &w); err != nil {
		return payments.StoreEvent{}, fmt.Errorf("revenuecat: unreadable webhook: %w", err)
	}
	e := w.Event
	if e.ID == "" || e.Type == "" {
		return payments.StoreEvent{}, errors.New("revenuecat: the event lacks its id or type")
	}
	out := payments.StoreEvent{
		EventID:               e.ID,
		Kind:                  kind(&e),
		AppUserID:             e.AppUserID,
		Platform:              platform(e.Store),
		StoreProductID:        e.ProductID,
		TransactionID:         e.TransactionID,
		OriginalTransactionID: e.OriginalTransactionID,
		Price:                 e.PriceInPurchasedCurrency,
		Environment:           entities.EnvProduction,
		Raw:                   body,
	}
	if e.Environment == "SANDBOX" {
		out.Environment = entities.EnvSandbox
	}
	if e.Currency != nil {
		out.Currency = *e.Currency
	}
	if e.ExpirationAtMs != nil {
		end := time.UnixMilli(*e.ExpirationAtMs).UTC()
		out.PeriodEnd = &end
	}
	return out, nil
}

// kind maps a RevenueCat event type to ours. RevenueCat reports a refund as
// a cancellation: by customer support for a subscription, and any
// cancellation of a purchase that does not renew (it has no period end).
// An uncancellation turns renewal back on. Events that change nothing here
// (transfers, tests…) are recorded only.
func kind(e *event) payments.StoreEventKind {
	switch e.Type {
	case "INITIAL_PURCHASE", "NON_RENEWING_PURCHASE":
		return payments.StorePurchase
	case "RENEWAL":
		return payments.StoreRenewal
	case "CANCELLATION":
		if (e.CancelReason != nil && *e.CancelReason == "CUSTOMER_SUPPORT") || e.ExpirationAtMs == nil {
			return payments.StoreRefund
		}
		return payments.StoreCancellation
	case "UNCANCELLATION":
		return payments.StoreUncancellation
	case "EXPIRATION":
		return payments.StoreExpiration
	case "BILLING_ISSUE":
		return payments.StoreBillingIssue
	case "PRODUCT_CHANGE":
		return payments.StoreProductChange
	}
	return payments.StoreOther
}

// platform is where a store's purchases happen; other stores RevenueCat
// serves (Stripe, Amazon…) are not used by the app.
func platform(store string) entities.Platform {
	switch store {
	case "APP_STORE":
		return entities.PlatformIOS
	case "PLAY_STORE":
		return entities.PlatformAndroid
	}
	return ""
}
