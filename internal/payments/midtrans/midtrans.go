// Package midtrans is the Midtrans payment gateway: QRIS, e-wallets and bank
// virtual accounts through the Core API, cards through Snap (Midtrans' own
// payment page, so card details never reach us).
//
// Our order number is the Midtrans order_id, so it is also the provider
// reference that notifications and status checks name.
package midtrans

import (
	"bytes"
	"context"
	"crypto/sha512"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/payments"
	"github.com/pipigendut/dating-backend/internal/weblinks"
)

// Code is the provider's code in payment_providers.
const Code = "midtrans"

// Config is how to reach Midtrans.
type Config struct {
	ServerKey string
	// SignatureKey is the separate key Midtrans shows on newer accounts for
	// verifying webhook signatures. When empty, ServerKey is used.
	SignatureKey string
	Environment  entities.PaymentEnvironment
	// CoreURL and SnapURL override the environment's API addresses (tests).
	CoreURL string
	SnapURL string
	// Client defaults to one with a timeout.
	Client *http.Client
}

// Gateway talks to Midtrans.
type Gateway struct {
	cfg Config
	now func() time.Time
}

// New returns the gateway for cfg; the environment picks the API addresses.
func New(cfg Config) (*Gateway, error) {
	if cfg.ServerKey == "" {
		return nil, errors.New("midtrans: the server key is required")
	}
	switch cfg.Environment {
	case entities.EnvSandbox:
		cfg.CoreURL = or(cfg.CoreURL, "https://api.sandbox.midtrans.com")
		cfg.SnapURL = or(cfg.SnapURL, "https://app.sandbox.midtrans.com/snap")
	case entities.EnvProduction:
		cfg.CoreURL = or(cfg.CoreURL, "https://api.midtrans.com")
		cfg.SnapURL = or(cfg.SnapURL, "https://app.midtrans.com/snap")
	default:
		return nil, fmt.Errorf("midtrans: unknown environment %q (sandbox or production)", cfg.Environment)
	}
	if cfg.Client == nil {
		cfg.Client = &http.Client{Timeout: 20 * time.Second}
	}
	return &Gateway{cfg: cfg, now: time.Now}, nil
}

func or(v, def string) string {
	if v != "" {
		return v
	}
	return def
}

func (g *Gateway) Code() string { return Code }

// How long each channel can be paid. Short for the instant ones, a day for
// transfers people make from their bank app later.
var payWithin = map[string]time.Duration{
	"qris":        15 * time.Minute,
	"gopay":       15 * time.Minute,
	"shopeepay":   15 * time.Minute,
	"bca":         24 * time.Hour,
	"bni":         24 * time.Hour,
	"bri":         24 * time.Hour,
	"permata":     24 * time.Hour,
	"echannel":    24 * time.Hour,
	"credit_card": time.Hour,
}

// Midtrans reads times in Jakarta time.
var wib = time.FixedZone("WIB", 7*60*60)

const timeLayout = "2006-01-02 15:04:05 -0700"

func (g *Gateway) Charge(ctx context.Context, req payments.ChargeRequest) (entities.Checkout, string, time.Time, error) {
	within, ok := payWithin[req.Channel]
	if !ok {
		return entities.Checkout{}, "", time.Time{}, fmt.Errorf("midtrans: unknown channel %q", req.Channel)
	}
	order := req.Order
	if order.Currency != "IDR" {
		return entities.Checkout{}, "", time.Time{}, fmt.Errorf("midtrans: charges IDR only, not %s", order.Currency)
	}
	if order.Amount != math.Trunc(order.Amount) {
		return entities.Checkout{}, "", time.Time{}, fmt.Errorf("midtrans: IDR amounts are whole, got %.2f", order.Amount)
	}
	start := g.now().Truncate(time.Second)
	expiresAt := start.Add(within)
	minutes := int(within / time.Minute)
	amount := int64(order.Amount)

	body := map[string]any{
		"transaction_details": map[string]any{"order_id": order.Number, "gross_amount": amount},
		"item_details": []map[string]any{{
			"id": order.Product.Code, "name": truncate(order.Product.Name, 50), "price": amount, "quantity": 1,
		}},
		"customer_details": customer(req.Customer),
	}
	if req.Channel == "credit_card" {
		body["enabled_payments"] = []string{"credit_card"}
		body["credit_card"] = map[string]any{"secure": true}
		body["callbacks"] = map[string]any{"finish": weblinks.Order(order.ID.String())}
		body["expiry"] = map[string]any{"start_time": start.In(wib).Format(timeLayout), "unit": "minute", "duration": minutes}
		var res snapResponse
		if err := g.call(ctx, http.MethodPost, g.cfg.SnapURL+"/v1/transactions", body, &res); err != nil {
			return entities.Checkout{}, "", time.Time{}, err
		}
		if res.RedirectURL == "" {
			return entities.Checkout{}, "", time.Time{}, fmt.Errorf("midtrans: snap gave no redirect url: %v", res.ErrorMessages)
		}
		return entities.Checkout{RedirectURL: res.RedirectURL}, order.Number, expiresAt, nil
	}

	body["custom_expiry"] = map[string]any{"order_time": start.In(wib).Format(timeLayout), "expiry_duration": minutes, "unit": "minute"}
	back := weblinks.Order(order.ID.String())
	switch req.Channel {
	case "qris":
		body["payment_type"] = "qris"
		body["qris"] = map[string]any{"acquirer": "gopay"}
	case "gopay":
		body["payment_type"] = "gopay"
		body["gopay"] = map[string]any{"enable_callback": true, "callback_url": back}
	case "shopeepay":
		body["payment_type"] = "shopeepay"
		body["shopeepay"] = map[string]any{"callback_url": back}
	case "permata":
		body["payment_type"] = "permata"
	case "echannel":
		body["payment_type"] = "echannel"
		body["echannel"] = map[string]any{"bill_info1": "Payment:", "bill_info2": truncate("Swipee "+order.Number, 30)}
	default: // bca, bni, bri
		body["payment_type"] = "bank_transfer"
		body["bank_transfer"] = map[string]any{"bank": req.Channel}
	}
	var res chargeResponse
	if err := g.call(ctx, http.MethodPost, g.cfg.CoreURL+"/v2/charge", body, &res); err != nil {
		return entities.Checkout{}, "", time.Time{}, err
	}
	if res.StatusCode != "200" && res.StatusCode != "201" {
		return entities.Checkout{}, "", time.Time{}, fmt.Errorf("midtrans: charge refused (%s): %s", res.StatusCode, res.StatusMessage)
	}
	return res.checkout(req.Channel), order.Number, expiresAt, nil
}

func customer(c payments.Customer) map[string]any {
	d := map[string]any{"first_name": truncate(c.Name, 50)}
	if c.Email != "" {
		d["email"] = c.Email
	}
	return d
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

type action struct {
	Name string `json:"name"`
	URL  string `json:"url"`
}

type chargeResponse struct {
	StatusCode    string   `json:"status_code"`
	StatusMessage string   `json:"status_message"`
	Actions       []action `json:"actions"`
	QRString      string   `json:"qr_string"`
	VANumbers     []struct {
		Bank     string `json:"bank"`
		VANumber string `json:"va_number"`
	} `json:"va_numbers"`
	PermataVANumber string `json:"permata_va_number"`
	BillKey         string `json:"bill_key"`
	BillerCode      string `json:"biller_code"`
}

func (r *chargeResponse) action(name string) string {
	for _, a := range r.Actions {
		if a.Name == name {
			return a.URL
		}
	}
	return ""
}

func (r *chargeResponse) checkout(channel string) entities.Checkout {
	switch channel {
	case "qris":
		return entities.Checkout{QRString: r.QRString, QRImageURL: r.action("generate-qr-code")}
	case "gopay":
		return entities.Checkout{QRImageURL: r.action("generate-qr-code"), Deeplink: r.action("deeplink-redirect")}
	case "shopeepay":
		return entities.Checkout{Deeplink: r.action("deeplink-redirect")}
	case "permata":
		return entities.Checkout{Bank: "permata", VANumber: r.PermataVANumber}
	case "echannel":
		return entities.Checkout{Bank: "mandiri", BillerCode: r.BillerCode, BillKey: r.BillKey}
	}
	c := entities.Checkout{Bank: channel}
	if len(r.VANumbers) > 0 {
		c.VANumber = r.VANumbers[0].VANumber
	}
	return c
}

type snapResponse struct {
	Token         string   `json:"token"`
	RedirectURL   string   `json:"redirect_url"`
	ErrorMessages []string `json:"error_messages"`
}

func (g *Gateway) call(ctx context.Context, method, endpoint string, body, out any) error {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, endpoint, reader)
	if err != nil {
		return err
	}
	req.SetBasicAuth(g.cfg.ServerKey, "")
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := g.cfg.Client.Do(req)
	if err != nil {
		return fmt.Errorf("midtrans: %w", err)
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return fmt.Errorf("midtrans: %w", err)
	}
	if res.StatusCode >= 500 {
		return fmt.Errorf("midtrans: HTTP %d", res.StatusCode)
	}
	if err := json.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("midtrans: HTTP %d, unreadable answer: %w", res.StatusCode, err)
	}
	if res.StatusCode >= 400 && res.StatusCode != http.StatusNotFound {
		return fmt.Errorf("midtrans: HTTP %d: %s", res.StatusCode, raw)
	}
	return nil
}

// transaction is a notification body, and what the status endpoint answers.
type transaction struct {
	OrderID           string `json:"order_id"`
	TransactionID     string `json:"transaction_id"`
	TransactionStatus string `json:"transaction_status"`
	FraudStatus       string `json:"fraud_status"`
	StatusCode        string `json:"status_code"`
	StatusMessage     string `json:"status_message"`
	GrossAmount       string `json:"gross_amount"`
	SignatureKey      string `json:"signature_key"`
}

// ParseNotification checks the notification's signature,
// SHA-512(order_id + status_code + gross_amount + signature_key_or_server_key).
func (g *Gateway) ParseNotification(_ context.Context, _ http.Header, body []byte) (payments.Notification, error) {
	var t transaction
	if err := json.Unmarshal(body, &t); err != nil {
		return payments.Notification{}, fmt.Errorf("midtrans: unreadable notification: %w", err)
	}
	sigKey := or(g.cfg.SignatureKey, g.cfg.ServerKey)
	sum := sha512.Sum512([]byte(t.OrderID + t.StatusCode + t.GrossAmount + sigKey))
	want := hex.EncodeToString(sum[:])
	if subtle.ConstantTimeCompare([]byte(want), []byte(t.SignatureKey)) != 1 {
		return payments.Notification{}, errors.New("midtrans: wrong signature")
	}
	return g.notification(t, body)
}

// Status asks Midtrans about an order. One Midtrans never heard of (the
// charge did not go through) is still pending: nothing can pay it.
func (g *Gateway) Status(ctx context.Context, providerRef string) (payments.Notification, error) {
	var t transaction
	var raw json.RawMessage
	if err := g.call(ctx, http.MethodGet, g.cfg.CoreURL+"/v2/"+url.PathEscape(providerRef)+"/status", nil, &raw); err != nil {
		return payments.Notification{}, err
	}
	if err := json.Unmarshal(raw, &t); err != nil {
		return payments.Notification{}, fmt.Errorf("midtrans: unreadable status: %w", err)
	}
	if t.StatusCode == "404" {
		return payments.Notification{ProviderRef: providerRef, Status: entities.OrderPending}, nil
	}
	if t.TransactionStatus == "" {
		return payments.Notification{}, fmt.Errorf("midtrans: status %s: %s", t.StatusCode, t.StatusMessage)
	}
	return g.notification(t, raw)
}

func (g *Gateway) notification(t transaction, raw []byte) (payments.Notification, error) {
	if t.OrderID == "" || t.TransactionID == "" || t.TransactionStatus == "" {
		return payments.Notification{}, errors.New("midtrans: the transaction lacks its ids or status")
	}
	n := payments.Notification{
		// A status is told once per transaction; a card's fraud review can
		// tell "capture" twice (challenge, then accept).
		EventID:     t.TransactionID + ":" + t.TransactionStatus + ":" + t.FraudStatus,
		ProviderRef: t.OrderID,
		Status:      status(t.TransactionStatus, t.FraudStatus),
		Environment: g.cfg.Environment,
		Raw:         raw,
	}
	if t.GrossAmount != "" {
		amount, err := strconv.ParseFloat(t.GrossAmount, 64)
		if err != nil {
			return payments.Notification{}, fmt.Errorf("midtrans: gross_amount %q: %w", t.GrossAmount, err)
		}
		n.Amount = &amount
	}
	return n, nil
}

// status maps a Midtrans transaction status to ours. A card capture counts
// once fraud detection accepts it; one under review stays pending.
func status(transactionStatus, fraudStatus string) entities.OrderStatus {
	switch transactionStatus {
	case "settlement":
		return entities.OrderPaid
	case "capture":
		switch fraudStatus {
		case "", "accept":
			return entities.OrderPaid
		case "deny":
			return entities.OrderFailed
		}
		return entities.OrderPending
	case "deny", "failure":
		return entities.OrderFailed
	case "cancel":
		return entities.OrderCanceled
	case "expire":
		return entities.OrderExpired
	case "refund":
		return entities.OrderRefunded
	}
	// pending, authorize, and partial_refund (the order stays paid; an admin
	// settles the rest) change nothing.
	return entities.OrderPending
}
