package midtrans

import (
	"context"
	"crypto/sha512"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/payments"
	"github.com/pipigendut/dating-backend/internal/weblinks"
)

const serverKey = "SB-Mid-server-test"

var fixedNow = time.Date(2026, 11, 28, 15, 0, 0, 0, time.UTC)

// fakeMidtrans answers like Midtrans and keeps the last request.
type fakeMidtrans struct {
	t       *testing.T
	path    string
	auth    string
	body    map[string]any
	answer  string
	httpErr int
}

func (f *fakeMidtrans) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.path = r.URL.Path
	user, pass, _ := r.BasicAuth()
	f.auth = user + ":" + pass
	f.body = nil
	if raw, _ := io.ReadAll(r.Body); len(raw) > 0 {
		if err := json.Unmarshal(raw, &f.body); err != nil {
			f.t.Fatalf("request body: %v", err)
		}
	}
	if f.httpErr != 0 {
		w.WriteHeader(f.httpErr)
	}
	_, _ = io.WriteString(w, f.answer)
}

func newGateway(t *testing.T, answer string) (*Gateway, *fakeMidtrans) {
	t.Helper()
	t.Setenv(weblinks.Env, "https://app.example.com")
	fake := &fakeMidtrans{t: t, answer: answer}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	g, err := New(Config{ServerKey: serverKey, Environment: entities.EnvSandbox, CoreURL: srv.URL, SnapURL: srv.URL + "/snap"})
	if err != nil {
		t.Fatal(err)
	}
	g.now = func() time.Time { return fixedNow }
	return g, fake
}

func chargeRequest(channel string) payments.ChargeRequest {
	return payments.ChargeRequest{
		Order: &entities.Order{
			BaseModel: entities.BaseModel{ID: uuid.MustParse("11111111-2222-3333-4444-555555555555")},
			Number:    "SWP-20261128-ABC123", Amount: 49000, Currency: "IDR",
			Product: entities.ProductSnapshot{Code: "plus_1m", Name: "Plus · 1 month"},
		},
		Channel:  channel,
		Customer: payments.Customer{Name: "Rina", Email: "rina@example.com"},
	}
}

func TestChargeQRIS(t *testing.T) {
	g, fake := newGateway(t, `{"status_code":"201","transaction_status":"pending","qr_string":"000201...","actions":[{"name":"generate-qr-code","method":"GET","url":"https://qr.example/x"}]}`)
	checkout, ref, expiresAt, err := g.Charge(context.Background(), chargeRequest("qris"))
	if err != nil {
		t.Fatal(err)
	}
	if fake.path != "/v2/charge" || fake.auth != serverKey+":" {
		t.Fatalf("called %s as %q", fake.path, fake.auth)
	}
	if fake.body["payment_type"] != "qris" {
		t.Fatalf("payment_type = %v", fake.body["payment_type"])
	}
	details := fake.body["transaction_details"].(map[string]any)
	if details["order_id"] != "SWP-20261128-ABC123" || details["gross_amount"] != float64(49000) {
		t.Fatalf("transaction_details = %v", details)
	}
	expiry := fake.body["custom_expiry"].(map[string]any)
	if expiry["order_time"] != "2026-11-28 22:00:00 +0700" || expiry["expiry_duration"] != float64(15) || expiry["unit"] != "minute" {
		t.Fatalf("custom_expiry = %v", expiry)
	}
	if ref != "SWP-20261128-ABC123" || !expiresAt.Equal(fixedNow.Add(15*time.Minute)) {
		t.Fatalf("ref %q, expires %v", ref, expiresAt)
	}
	if checkout.QRString != "000201..." || checkout.QRImageURL != "https://qr.example/x" {
		t.Fatalf("checkout = %+v", checkout)
	}
}

func TestChargeChannels(t *testing.T) {
	cases := []struct {
		channel, answer string
		check           func(t *testing.T, body map[string]any, c entities.Checkout)
	}{
		{"bca", `{"status_code":"201","va_numbers":[{"bank":"bca","va_number":"12345"}]}`, func(t *testing.T, body map[string]any, c entities.Checkout) {
			if body["payment_type"] != "bank_transfer" || body["bank_transfer"].(map[string]any)["bank"] != "bca" {
				t.Fatalf("body = %v", body)
			}
			if c.Bank != "bca" || c.VANumber != "12345" {
				t.Fatalf("checkout = %+v", c)
			}
		}},
		{"permata", `{"status_code":"201","permata_va_number":"8562"}`, func(t *testing.T, body map[string]any, c entities.Checkout) {
			if body["payment_type"] != "permata" || c.VANumber != "8562" || c.Bank != "permata" {
				t.Fatalf("body %v, checkout %+v", body, c)
			}
		}},
		{"echannel", `{"status_code":"201","bill_key":"990","biller_code":"70012"}`, func(t *testing.T, body map[string]any, c entities.Checkout) {
			info := body["echannel"].(map[string]any)
			if len(info["bill_info2"].(string)) > 30 || c.BillKey != "990" || c.BillerCode != "70012" || c.Bank != "mandiri" {
				t.Fatalf("echannel %v, checkout %+v", info, c)
			}
		}},
		{"gopay", `{"status_code":"201","actions":[{"name":"generate-qr-code","url":"https://qr"},{"name":"deeplink-redirect","url":"gojek://pay"}]}`, func(t *testing.T, body map[string]any, c entities.Checkout) {
			if body["gopay"].(map[string]any)["callback_url"] != "https://app.example.com/payments/11111111-2222-3333-4444-555555555555" {
				t.Fatalf("gopay = %v", body["gopay"])
			}
			if c.Deeplink != "gojek://pay" || c.QRImageURL != "https://qr" {
				t.Fatalf("checkout = %+v", c)
			}
		}},
		{"shopeepay", `{"status_code":"201","actions":[{"name":"deeplink-redirect","url":"shopeeid://pay"}]}`, func(t *testing.T, body map[string]any, c entities.Checkout) {
			if c.Deeplink != "shopeeid://pay" || body["shopeepay"] == nil {
				t.Fatalf("body %v, checkout %+v", body, c)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.channel, func(t *testing.T) {
			g, fake := newGateway(t, tc.answer)
			c, _, _, err := g.Charge(context.Background(), chargeRequest(tc.channel))
			if err != nil {
				t.Fatal(err)
			}
			tc.check(t, fake.body, c)
		})
	}
}

func TestChargeCardGoesThroughSnap(t *testing.T) {
	g, fake := newGateway(t, `{"token":"tok","redirect_url":"https://app.sandbox.midtrans.com/snap/v3/redirection/tok"}`)
	c, ref, expiresAt, err := g.Charge(context.Background(), chargeRequest("credit_card"))
	if err != nil {
		t.Fatal(err)
	}
	if fake.path != "/snap/v1/transactions" {
		t.Fatalf("called %s", fake.path)
	}
	if got := fake.body["enabled_payments"].([]any); len(got) != 1 || got[0] != "credit_card" {
		t.Fatalf("enabled_payments = %v", got)
	}
	if fake.body["callbacks"].(map[string]any)["finish"] != "https://app.example.com/payments/11111111-2222-3333-4444-555555555555" {
		t.Fatalf("callbacks = %v", fake.body["callbacks"])
	}
	if c.RedirectURL == "" || ref != "SWP-20261128-ABC123" || !expiresAt.Equal(fixedNow.Add(time.Hour)) {
		t.Fatalf("checkout %+v, ref %q, expires %v", c, ref, expiresAt)
	}
}

func TestChargeRefused(t *testing.T) {
	g, _ := newGateway(t, `{"status_code":"406","status_message":"duplicate order_id"}`)
	if _, _, _, err := g.Charge(context.Background(), chargeRequest("qris")); err == nil || !strings.Contains(err.Error(), "duplicate") {
		t.Fatalf("err = %v", err)
	}
	g, _ = newGateway(t, `{"error_messages":["unauthorized"]}`)
	if _, _, _, err := g.Charge(context.Background(), chargeRequest("credit_card")); err == nil {
		t.Fatal("a snap answer without a redirect url was accepted")
	}
	req := chargeRequest("qris")
	req.Order.Currency = "USD"
	if _, _, _, err := g.Charge(context.Background(), req); err == nil {
		t.Fatal("a USD order was charged")
	}
	if _, _, _, err := g.Charge(context.Background(), chargeRequest("alipay")); err == nil {
		t.Fatal("an unknown channel was charged")
	}
}

func notification(status, fraud, amount string, key string) []byte {
	sum := sha512.Sum512([]byte("SWP-1" + "200" + amount + key))
	body, _ := json.Marshal(map[string]string{
		"order_id": "SWP-1", "transaction_id": "tx-1", "transaction_status": status, "fraud_status": fraud,
		"status_code": "200", "gross_amount": amount, "signature_key": hex.EncodeToString(sum[:]),
	})
	return body
}

func TestParseNotification(t *testing.T) {
	g, _ := newGateway(t, `{}`)
	ctx := context.Background()

	n, err := g.ParseNotification(ctx, nil, notification("settlement", "accept", "49000.00", serverKey))
	if err != nil {
		t.Fatal(err)
	}
	if n.Status != entities.OrderPaid || n.ProviderRef != "SWP-1" || n.Amount == nil || *n.Amount != 49000 || n.Environment != entities.EnvSandbox {
		t.Fatalf("notification = %+v", n)
	}

	if _, err := g.ParseNotification(ctx, nil, notification("settlement", "", "49000.00", "another-key")); err == nil {
		t.Fatal("a notification signed with another key was accepted")
	}
	forged := notification("settlement", "", "49000.00", serverKey)
	forged = []byte(strings.Replace(string(forged), `"49000.00"`, `"1.00"`, 1))
	if _, err := g.ParseNotification(ctx, nil, forged); err == nil {
		t.Fatal("a notification with a changed amount was accepted")
	}

	review, _ := g.ParseNotification(ctx, nil, notification("capture", "challenge", "49000.00", serverKey))
	accepted, _ := g.ParseNotification(ctx, nil, notification("capture", "accept", "49000.00", serverKey))
	if review.Status != entities.OrderPending || accepted.Status != entities.OrderPaid || review.EventID == accepted.EventID {
		t.Fatalf("challenge %+v, accept %+v", review, accepted)
	}
}

func TestParseNotificationWithSignatureKey(t *testing.T) {
	const sigKey = "separate-signature-key"
	g, err := New(Config{ServerKey: serverKey, SignatureKey: sigKey, Environment: entities.EnvSandbox})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()

	n, err := g.ParseNotification(ctx, nil, notification("settlement", "accept", "49000.00", sigKey))
	if err != nil {
		t.Fatal(err)
	}
	if n.Status != entities.OrderPaid {
		t.Fatalf("status = %s, want paid", n.Status)
	}
	if _, err := g.ParseNotification(ctx, nil, notification("settlement", "accept", "49000.00", serverKey)); err == nil {
		t.Fatal("notification signed with serverKey was accepted when SignatureKey is set")
	}
}

func TestStatusMapping(t *testing.T) {
	cases := map[[2]string]entities.OrderStatus{
		{"settlement", ""}:     entities.OrderPaid,
		{"capture", "deny"}:    entities.OrderFailed,
		{"deny", ""}:           entities.OrderFailed,
		{"failure", ""}:        entities.OrderFailed,
		{"cancel", ""}:         entities.OrderCanceled,
		{"expire", ""}:         entities.OrderExpired,
		{"refund", ""}:         entities.OrderRefunded,
		{"partial_refund", ""}: entities.OrderPending,
		{"pending", ""}:        entities.OrderPending,
	}
	for in, want := range cases {
		if got := status(in[0], in[1]); got != want {
			t.Errorf("status(%q, %q) = %s, want %s", in[0], in[1], got, want)
		}
	}
}

func TestStatus(t *testing.T) {
	g, fake := newGateway(t, `{"status_code":"404","status_message":"Transaction doesn't exist."}`)
	fake.httpErr = http.StatusNotFound
	n, err := g.Status(context.Background(), "SWP-1")
	if err != nil || n.Status != entities.OrderPending {
		t.Fatalf("unknown order: %+v, %v", n, err)
	}
	if fake.path != "/v2/SWP-1/status" {
		t.Fatalf("called %s", fake.path)
	}

	g, _ = newGateway(t, `{"status_code":"200","order_id":"SWP-1","transaction_id":"tx-1","transaction_status":"settlement","gross_amount":"49000.00"}`)
	n, err = g.Status(context.Background(), "SWP-1")
	if err != nil || n.Status != entities.OrderPaid || *n.Amount != 49000 || n.EventID == "" {
		t.Fatalf("paid order: %+v, %v", n, err)
	}

	g, fake = newGateway(t, `oops`)
	fake.httpErr = http.StatusBadGateway
	if _, err := g.Status(context.Background(), "SWP-1"); err == nil {
		t.Fatal("a failing Midtrans was read as an answer")
	}
}

func TestNew(t *testing.T) {
	if _, err := New(Config{ServerKey: "k", Environment: "staging"}); err == nil {
		t.Fatal("an unknown environment was accepted")
	}
	if _, err := New(Config{Environment: entities.EnvSandbox}); err == nil {
		t.Fatal("a missing server key was accepted")
	}
}
