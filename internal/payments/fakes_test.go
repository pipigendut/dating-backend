package payments

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
)

// The fakes verify a notification by a header and read a JSON body of their
// own shape.

const signatureHeader = "X-Fake-Signature"

type fakeGateway struct {
	code string

	mu         sync.Mutex
	charges    []ChargeRequest
	failCharge bool
	// statuses answer Status, by provider ref.
	statuses map[string]Notification
}

func (g *fakeGateway) Code() string { return g.code }

func (g *fakeGateway) Charge(_ context.Context, req ChargeRequest) (entities.Checkout, string, time.Time, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.failCharge {
		return entities.Checkout{}, "", time.Time{}, errors.New("gateway down")
	}
	g.charges = append(g.charges, req)
	ref := "ref-" + req.Order.Number
	return entities.Checkout{QRString: "qr:" + ref}, ref, time.Now().Add(15 * time.Minute).Truncate(time.Second), nil
}

type fakeNotification struct {
	ID     string   `json:"id"`
	Ref    string   `json:"ref"`
	Status string   `json:"status"`
	Amount *float64 `json:"amount"`
	Fee    *float64 `json:"fee"`
}

func (g *fakeGateway) ParseNotification(_ context.Context, header http.Header, body []byte) (Notification, error) {
	if header.Get(signatureHeader) != "valid" {
		return Notification{}, errors.New("bad signature")
	}
	var n fakeNotification
	if err := json.Unmarshal(body, &n); err != nil {
		return Notification{}, err
	}
	return Notification{
		EventID: n.ID, ProviderRef: n.Ref, Status: entities.OrderStatus(n.Status), Amount: n.Amount, Fee: n.Fee,
		Environment: entities.EnvSandbox, Raw: body,
	}, nil
}

func (g *fakeGateway) Status(_ context.Context, ref string) (Notification, error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	if n, ok := g.statuses[ref]; ok {
		return n, nil
	}
	return Notification{ProviderRef: ref, Status: entities.OrderPending}, nil
}

type fakeStore struct{ code string }

func (s *fakeStore) Code() string { return s.code }

type fakeStoreEvent struct {
	ID         string     `json:"id"`
	Kind       string     `json:"kind"`
	User       string     `json:"user"`
	Platform   string     `json:"platform"`
	Product    string     `json:"product"`
	Tx         string     `json:"tx"`
	OriginalTx string     `json:"original_tx"`
	Price      *float64   `json:"price"`
	Currency   string     `json:"currency"`
	PeriodEnd  *time.Time `json:"period_end"`
}

func (s *fakeStore) ParseNotification(_ context.Context, header http.Header, body []byte) (StoreEvent, error) {
	if header.Get(signatureHeader) != "valid" {
		return StoreEvent{}, errors.New("bad signature")
	}
	var e fakeStoreEvent
	if err := json.Unmarshal(body, &e); err != nil {
		return StoreEvent{}, err
	}
	return StoreEvent{
		EventID: e.ID, Kind: StoreEventKind(e.Kind), AppUserID: e.User, Platform: entities.Platform(e.Platform),
		StoreProductID: e.Product, TransactionID: e.Tx, OriginalTransactionID: e.OriginalTx,
		Price: e.Price, Currency: e.Currency, PeriodEnd: e.PeriodEnd, Environment: entities.EnvProduction, Raw: body,
	}, nil
}
