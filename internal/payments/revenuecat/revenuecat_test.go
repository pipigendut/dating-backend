package revenuecat

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/payments"
)

const secret = "Bearer webhook-secret"

func webhookBody(t *testing.T, fields map[string]any) []byte {
	t.Helper()
	ev := map[string]any{
		"id": "evt-1", "type": "INITIAL_PURCHASE", "app_user_id": "6f1c0e52-1d1a-4c2b-9f0e-3a2b1c0d9e8f",
		"product_id": "plus_1m", "store": "APP_STORE", "environment": "PRODUCTION",
		"transaction_id": "tx-2", "original_transaction_id": "tx-1",
		"price_in_purchased_currency": 49000, "currency": "IDR", "expiration_at_ms": int64(1798761600000),
	}
	for k, v := range fields {
		ev[k] = v
	}
	body, err := json.Marshal(map[string]any{"api_version": "1.0", "event": ev})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func parse(t *testing.T, fields map[string]any) payments.StoreEvent {
	t.Helper()
	s, _ := New(secret)
	e, err := s.ParseNotification(context.Background(), http.Header{"Authorization": {secret}}, webhookBody(t, fields))
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func TestParsePurchase(t *testing.T) {
	e := parse(t, nil)
	end := time.UnixMilli(1798761600000).UTC()
	if e.EventID != "evt-1" || e.Kind != payments.StorePurchase || e.Platform != entities.PlatformIOS ||
		e.StoreProductID != "plus_1m" || e.TransactionID != "tx-2" || e.OriginalTransactionID != "tx-1" ||
		e.Price == nil || *e.Price != 49000 || e.Currency != "IDR" || e.PeriodEnd == nil || !e.PeriodEnd.Equal(end) ||
		e.Environment != entities.EnvProduction || e.AppUserID != "6f1c0e52-1d1a-4c2b-9f0e-3a2b1c0d9e8f" {
		t.Fatalf("event = %+v", e)
	}
	if sandbox := parse(t, map[string]any{"environment": "SANDBOX", "store": "PLAY_STORE"}); sandbox.Environment != entities.EnvSandbox || sandbox.Platform != entities.PlatformAndroid {
		t.Fatalf("sandbox Play event = %+v", sandbox)
	}
	if stripe := parse(t, map[string]any{"store": "STRIPE"}); stripe.Platform != "" {
		t.Fatalf("a Stripe event got platform %q", stripe.Platform)
	}
}

func TestKinds(t *testing.T) {
	cases := []struct {
		name   string
		fields map[string]any
		want   payments.StoreEventKind
	}{
		{"renewal", map[string]any{"type": "RENEWAL"}, payments.StoreRenewal},
		{"consumable", map[string]any{"type": "NON_RENEWING_PURCHASE", "expiration_at_ms": nil}, payments.StorePurchase},
		{"auto-renew off", map[string]any{"type": "CANCELLATION", "cancel_reason": "UNSUBSCRIBE"}, payments.StoreCancellation},
		{"subscription refund", map[string]any{"type": "CANCELLATION", "cancel_reason": "CUSTOMER_SUPPORT"}, payments.StoreRefund},
		{"consumable refund", map[string]any{"type": "CANCELLATION", "cancel_reason": "UNKNOWN", "expiration_at_ms": nil}, payments.StoreRefund},
		{"expiration", map[string]any{"type": "EXPIRATION"}, payments.StoreExpiration},
		{"billing issue", map[string]any{"type": "BILLING_ISSUE"}, payments.StoreBillingIssue},
		{"product change", map[string]any{"type": "PRODUCT_CHANGE"}, payments.StoreProductChange},
		{"test", map[string]any{"type": "TEST"}, payments.StoreOther},
		{"uncancellation", map[string]any{"type": "UNCANCELLATION"}, payments.StoreUncancellation},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := parse(t, tc.fields).Kind; got != tc.want {
				t.Fatalf("kind = %s, want %s", got, tc.want)
			}
		})
	}
}

func TestRefusesUnauthenticated(t *testing.T) {
	s, _ := New(secret)
	body := webhookBody(t, nil)
	for _, header := range []http.Header{{}, {"Authorization": {"Bearer guess"}}} {
		if _, err := s.ParseNotification(context.Background(), header, body); err == nil {
			t.Fatalf("accepted with %v", header)
		}
	}
	if _, err := s.ParseNotification(context.Background(), http.Header{"Authorization": {secret}}, []byte(`{"event":{}}`)); err == nil {
		t.Fatal("accepted an event without id")
	}
	if _, err := New(""); err == nil {
		t.Fatal("an empty authorization value was accepted")
	}
}
