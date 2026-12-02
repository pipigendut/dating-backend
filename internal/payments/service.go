package payments

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

var logger = logging.Component("payments")

// Service runs payments: orders the app creates, notifications the providers
// send, and what admins configure.
type Service struct {
	db       *gorm.DB
	registry *Registry
	now      func() time.Time
}

func NewService(db *gorm.DB, registry *Registry) *Service {
	return &Service{db: db, registry: registry, now: time.Now}
}

// OfferedMethod is a way to pay for a product on a platform.
type OfferedMethod struct {
	Method *entities.PaymentMethod
	// StoreProductID is set for a store method: what to buy with the
	// store's SDK.
	StoreProductID *string
}

// Methods lists the methods the user can pay a product with on a platform,
// in display order. A store method is listed when the product is sold in
// that store; it is bought there, not ordered here.
func (s *Service) Methods(ctx context.Context, productCode string, platform entities.Platform) ([]OfferedMethod, error) {
	if platform == "" {
		return nil, ErrPlatformRequired
	}
	product, err := s.sellableProduct(ctx, s.db.WithContext(ctx), productCode)
	if err != nil {
		return nil, err
	}
	methods, err := s.liveMethods(s.db.WithContext(ctx).Where("? = ANY(payment_methods.platforms)", string(platform)))
	if err != nil {
		return nil, err
	}
	out := make([]OfferedMethod, 0, len(methods))
	for i := range methods {
		m := &methods[i]
		if m.MethodGroup != entities.MethodGroupStore {
			out = append(out, OfferedMethod{Method: m})
			continue
		}
		if id := product.StoreProductID(platform); id != nil {
			out = append(out, OfferedMethod{Method: m, StoreProductID: id})
		}
	}
	return out, nil
}

// liveMethods are the active methods whose provider is active and
// configured.
func (s *Service) liveMethods(q *gorm.DB) ([]entities.PaymentMethod, error) {
	var methods []entities.PaymentMethod
	err := q.Joins("Provider").Preload("Icon").
		Where("payment_methods.is_active AND \"Provider\".is_active").
		Order("payment_methods.sort_order, payment_methods.code").
		Find(&methods).Error
	if err != nil {
		return nil, err
	}
	live := methods[:0]
	for _, m := range methods {
		if s.registry.Configured(m.Provider.Code, m.Provider.Kind) {
			live = append(live, m)
		}
	}
	return live, nil
}

// sellableProduct is an active product of an active plan, with its plan.
func (s *Service) sellableProduct(ctx context.Context, q *gorm.DB, code string) (*entities.Product, error) {
	var p entities.Product
	err := q.Preload("Plan").Where("code = ? AND is_active", code).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrProductUnavailable
	}
	if err != nil {
		return nil, err
	}
	if p.Kind == entities.ProductSubscription && (p.Plan == nil || !p.Plan.IsActive) {
		return nil, ErrProductUnavailable
	}
	return &p, nil
}

// CreateOrder creates an order for a product, to be paid with a gateway
// method, and has the gateway charge it. The order returned carries what
// the client needs to pay (Checkout) and until when. Its price is the
// Quote's: an upgrade has the running subscription's worth taken off, and
// one that costs nothing is done at once (the order comes back paid, and no
// method is needed).
func (s *Service) CreateOrder(ctx context.Context, userID uuid.UUID, productCode, methodCode string, platform entities.Platform) (*entities.Order, error) {
	if platform == "" {
		return nil, ErrPlatformRequired
	}
	db := s.db.WithContext(ctx)
	product, err := s.sellableProduct(ctx, db, productCode)
	if err != nil {
		return nil, err
	}
	q, err := s.quote(db, userID, product, s.now())
	if err != nil {
		return nil, err
	}
	if q.CreditOrderID != nil {
		// One upgrade at a time from the same pass: its worth is used once.
		var pending int64
		if err := db.Model(&entities.Order{}).
			Where("user_id = ? AND credit_order_id = ? AND status = ?", userID, *q.CreditOrderID, entities.OrderPending).
			Count(&pending).Error; err != nil {
			return nil, err
		}
		if pending > 0 {
			return nil, ErrUpgradePending
		}
	}
	if q.Pay == 0 && q.Kind == QuoteUpgrade {
		return s.convert(ctx, userID, product, q, platform)
	}
	var method entities.PaymentMethod
	err = db.Preload("Provider").Where("code = ?", methodCode).First(&method).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrMethodUnavailable
	}
	if err != nil {
		return nil, err
	}
	if method.MethodGroup == entities.MethodGroupStore || (method.Provider != nil && method.Provider.Kind == entities.ProviderStore) {
		return nil, ErrStoreMethod
	}
	if !method.IsActive || method.Provider == nil || !method.Provider.IsActive || !method.OfferedOn(platform) {
		return nil, ErrMethodUnavailable
	}
	gateway, env, ok := s.registry.Gateway(method.Provider.Code)
	if !ok {
		return nil, ErrMethodUnavailable
	}
	var support entities.ProviderMethod
	if err := db.Where("provider_id = ? AND method_id = ?", method.Provider.ID, method.ID).First(&support).Error; err != nil {
		return nil, err
	}
	var user entities.User
	if err := db.Select("id", "full_name", "email").First(&user, "id = ?", userID).Error; err != nil {
		return nil, err
	}

	order := &entities.Order{
		UserID: userID, ProductID: product.ID, Product: snapshot(product),
		Amount: q.Pay, Currency: product.Currency,
		MethodID: method.ID, ProviderID: method.Provider.ID, Platform: platform,
		Status: entities.OrderPending, Environment: env,
	}
	upgrade(order, q)
	if err := s.insertOrder(db, order); err != nil {
		return nil, err
	}

	customer := Customer{ID: user.ID, Name: user.FullName}
	if user.Email != nil {
		customer.Email = *user.Email
	}
	checkout, ref, expiresAt, err := gateway.Charge(ctx, ChargeRequest{Order: order, Channel: support.ProviderChannel, Customer: customer})
	if err != nil {
		// The provider never took it (refused, unreachable): the user got
		// nothing to pay with, so there is no order to keep. An order fails
		// only when its provider says so (a notification).
		logger.WarnContext(ctx, "charge refused", "provider", method.Provider.Code, "order", order.Number, "error", err)
		if derr := db.Unscoped().Delete(order).Error; derr != nil {
			return nil, derr
		}
		return nil, ErrChargeFailed
	}
	order.Checkout, order.ProviderRef, order.ExpiresAt = &checkout, &ref, &expiresAt
	if err := db.Model(order).Select("checkout", "provider_ref", "expires_at", "updated_at").Updates(order).Error; err != nil {
		return nil, err
	}
	order.Method, order.Provider = &method, method.Provider
	return order, nil
}

// upgrade marks an order as the upgrade q works out: it starts the plan when
// paid, for q.Days, with q.Credit taken off.
func upgrade(order *entities.Order, q *Quote) {
	if q.Kind != QuoteUpgrade {
		return
	}
	days := q.Days
	order.Days = &days
	order.Credit = q.Credit
	order.CreditOrderID = q.CreditOrderID
}

// convert does an upgrade whose price the running pass's worth covers:
// nothing to pay, so it is recorded as a paid order of 0, with the method
// of the pass it converts, and the plan changes at once.
func (s *Service) convert(ctx context.Context, userID uuid.UUID, product *entities.Product, q *Quote, platform entities.Platform) (*entities.Order, error) {
	var order *entities.Order
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var pass entities.Order
		if err := tx.First(&pass, "id = ?", *q.CreditOrderID).Error; err != nil {
			return err
		}
		now := s.now()
		zero := 0.0
		order = &entities.Order{
			UserID: userID, ProductID: product.ID, Product: snapshot(product),
			Amount: 0, Currency: product.Currency, Fee: &zero, Net: &zero,
			MethodID: pass.MethodID, ProviderID: pass.ProviderID, Platform: platform,
			Status: entities.OrderPaid, Environment: pass.Environment, PaidAt: &now,
		}
		upgrade(order, q)
		if err := s.insertOrder(tx, order); err != nil {
			return err
		}
		return s.grant(tx, order, nil, now)
	})
	if err != nil {
		return nil, err
	}
	return s.Order(ctx, userID, order.ID)
}

func snapshot(p *entities.Product) entities.ProductSnapshot {
	snap := entities.ProductSnapshot{Code: p.Code, Name: p.Name, Kind: p.Kind}
	if p.Plan != nil {
		snap.PlanName = p.Plan.Name
	}
	if p.Days != nil {
		snap.Days = *p.Days
	}
	if p.ItemType != nil {
		snap.ItemType = *p.ItemType
	}
	if p.Amount != nil {
		snap.Amount = *p.Amount
	}
	return snap
}

// insertOrder creates an order under a new number, drawing another on the
// rare clash.
func (s *Service) insertOrder(tx *gorm.DB, order *entities.Order) error {
	for attempt := 0; ; attempt++ {
		order.ID = uuid.New()
		order.Number = orderNumber(s.now())
		// A savepoint, so a clash does not abort the caller's transaction.
		err := tx.Transaction(func(tx *gorm.DB) error { return tx.Omit("Method", "Provider").Create(order).Error })
		if err == nil || attempt == 4 || !isUniqueViolation(err, "orders_number_key") {
			return err
		}
	}
}

// numberAlphabet leaves out characters easily misread (0/O, 1/I/L).
const numberAlphabet = "23456789ABCDEFGHJKMNPQRSTUVWXYZ"

// orderNumber is the human-readable number of an order: SWP-YYYYMMDD-XXXXXX.
func orderNumber(now time.Time) string {
	b := make([]byte, 6)
	for i := range b {
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(numberAlphabet))))
		if err != nil {
			panic(err) // crypto/rand does not fail on supported platforms
		}
		b[i] = numberAlphabet[n.Int64()]
	}
	return fmt.Sprintf("SWP-%s-%s", now.UTC().Format("20060102"), b)
}

// Order is one of the user's orders.
func (s *Service) Order(ctx context.Context, userID, orderID uuid.UUID) (*entities.Order, error) {
	var order entities.Order
	err := s.db.WithContext(ctx).Preload("Method").Preload("Provider").
		Where("id = ? AND user_id = ?", orderID, userID).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrOrderNotFound
	}
	return &order, err
}

// Orders is the user's order history, newest first.
func (s *Service) Orders(ctx context.Context, userID uuid.UUID, page repository.Page) ([]entities.Order, int64, error) {
	page = page.Normalize()
	q := s.db.WithContext(ctx).Model(&entities.Order{}).Where("user_id = ?", userID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var orders []entities.Order
	err := q.Preload("Method").Preload("Provider").Order("created_at DESC").Offset(page.Offset()).Limit(page.Size).Find(&orders).Error
	return orders, total, err
}
