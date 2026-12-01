package payments

import (
	"context"
	"errors"
	"fmt"
	"log"
	"math"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// HandleWebhook takes a notification a provider sent to its webhook. It
// returns nil once the notification is recorded: what it changed, or why it
// changed nothing, is on its payment event. An error means nothing was
// recorded (ErrUnknownProvider, ErrUnverified, or a failure worth a retry by
// the provider).
func (s *Service) HandleWebhook(ctx context.Context, providerCode string, header http.Header, body []byte) error {
	provider, err := s.provider(ctx, providerCode)
	if err != nil {
		return err
	}
	switch provider.Kind {
	case entities.ProviderGateway:
		return s.HandleGatewayNotification(ctx, providerCode, header, body)
	case entities.ProviderStore:
		return s.HandleStoreEvent(ctx, providerCode, header, body)
	}
	return ErrUnknownProvider
}

func (s *Service) provider(ctx context.Context, code string) (*entities.PaymentProvider, error) {
	var p entities.PaymentProvider
	err := s.db.WithContext(ctx).Where("code = ?", code).First(&p).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrUnknownProvider
	}
	return &p, err
}

// HandleGatewayNotification applies what a gateway says about a transaction
// to its order.
func (s *Service) HandleGatewayNotification(ctx context.Context, providerCode string, header http.Header, body []byte) error {
	gateway, _, ok := s.registry.Gateway(providerCode)
	if !ok {
		return ErrUnknownProvider
	}
	provider, err := s.provider(ctx, providerCode)
	if err != nil {
		return err
	}
	n, err := gateway.ParseNotification(ctx, header, body)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnverified, err)
	}
	return s.applyNotification(ctx, provider, n)
}

// outcome is what a notification did: Err is why it changed nothing.
type outcome struct {
	orderID *uuid.UUID
	err     string
}

func ignored(format string, args ...any) outcome { return outcome{err: fmt.Sprintf(format, args...)} }

// record stores a notification and applies it, in one transaction: either
// both happen or neither does, and a retry by the provider applies it then.
// A notification seen before (same external id) is acknowledged and skipped.
func (s *Service) record(ctx context.Context, providerID uuid.UUID, externalID, eventType string, raw []byte, apply func(tx *gorm.DB) (outcome, error)) error {
	if externalID == "" {
		return fmt.Errorf("%w: the notification has no id", ErrUnverified)
	}
	if len(raw) == 0 {
		raw = []byte("{}")
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		event := entities.PaymentEvent{
			ID: uuid.New(), ReceivedAt: s.now(), ProviderID: providerID, ExternalID: externalID,
			EventType: eventType, Payload: raw,
		}
		res := tx.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "provider_id"}, {Name: "external_id"}}, DoNothing: true}).Create(&event)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		out, err := apply(tx)
		if err != nil {
			return err
		}
		now := s.now()
		updates := map[string]any{"processed_at": now, "order_id": out.orderID}
		if out.err != "" {
			updates["error"] = out.err
			log.Printf("[Payments] event %s (%s): %s", externalID, eventType, out.err)
		}
		return tx.Model(&event).UpdateColumns(updates).Error
	})
}

func (s *Service) applyNotification(ctx context.Context, provider *entities.PaymentProvider, n Notification) error {
	return s.record(ctx, provider.ID, n.EventID, string(n.Status), n.Raw, func(tx *gorm.DB) (outcome, error) {
		var order entities.Order
		err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
			Where("provider_id = ? AND provider_ref = ?", provider.ID, n.ProviderRef).First(&order).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ignored("no order with reference %q", n.ProviderRef), nil
		}
		if err != nil {
			return outcome{}, err
		}
		out := outcome{orderID: &order.ID}
		switch {
		case order.Status == n.Status:
			out.err = fmt.Sprintf("ignored: the order is already %s", order.Status)
			return out, nil
		case !order.Status.CanBecome(n.Status):
			out.err = fmt.Sprintf("ignored: the order is %s and cannot become %s", order.Status, n.Status)
			return out, nil
		}
		now := s.now()
		switch n.Status {
		case entities.OrderPaid:
			if n.Amount == nil || entities.Cents(*n.Amount) != entities.Cents(order.Amount) {
				paid := "no amount"
				if n.Amount != nil {
					paid = fmt.Sprintf("%.2f", *n.Amount)
				}
				reason := fmt.Sprintf("paid amount %s differs from the order amount %.2f %s", paid, order.Amount, order.Currency)
				out.err = reason
				return out, s.setStatus(tx, &order, entities.OrderFailed, map[string]any{"failure_reason": reason})
			}
			fee, err := s.fee(tx, &order, n.Fee)
			if err != nil {
				return outcome{}, err
			}
			updates := map[string]any{"paid_at": now, "fee": fee, "net": entities.RoundMoney(order.Amount - fee)}
			if n.Environment != "" {
				updates["environment"] = n.Environment
			}
			if err := s.setStatus(tx, &order, entities.OrderPaid, updates); err != nil {
				return outcome{}, err
			}
			return out, s.grant(tx, &order, nil, now)
		case entities.OrderRefunded:
			if err := s.setStatus(tx, &order, entities.OrderRefunded, map[string]any{"refunded_at": now}); err != nil {
				return outcome{}, err
			}
			return out, s.revokePass(tx, &order, now)
		default:
			updates := map[string]any{}
			if n.Status == entities.OrderFailed {
				updates["failure_reason"] = "declined by the provider"
			}
			return out, s.setStatus(tx, &order, n.Status, updates)
		}
	})
}

func (s *Service) setStatus(tx *gorm.DB, order *entities.Order, status entities.OrderStatus, updates map[string]any) error {
	updates["status"] = status
	updates["updated_at"] = s.now()
	order.Status = status
	return tx.Model(order).UpdateColumns(updates).Error
}

// fee is what the provider keeps of an order: what it said, or else what its
// fees for the method come to.
func (s *Service) fee(tx *gorm.DB, order *entities.Order, said *float64) (float64, error) {
	if said != nil {
		return entities.RoundMoney(*said), nil
	}
	var support entities.ProviderMethod
	err := tx.Where("provider_id = ? AND method_id = ?", order.ProviderID, order.MethodID).First(&support).Error
	if err != nil {
		return 0, err
	}
	return support.Fee(order.Amount), nil
}

// grant gives what a paid order bought. A store subscription runs until the
// store's period end (until); a web pass adds its days.
func (s *Service) grant(tx *gorm.DB, order *entities.Order, until *time.Time, now time.Time) error {
	var product entities.Product
	if err := tx.Preload("Plan").First(&product, "id = ?", order.ProductID).Error; err != nil {
		return err
	}
	switch order.Product.Kind {
	case entities.ProductSubscription:
		if product.Plan == nil {
			return fmt.Errorf("product %s has no plan", product.Code)
		}
		g := services.SubscriptionGrant{
			UserID: order.UserID, Plan: product.Plan, Days: order.Product.Days, Until: until,
			Source: entities.SubscriptionPaid, OrderID: &order.ID,
		}
		if order.StoreOriginalRef != nil {
			g.Replaces = s.fromChain(tx, order.ProviderID, *order.StoreOriginalRef)
		}
		if order.Platform != entities.PlatformWeb {
			platform := order.Platform
			g.StorePlatform, g.Renews = &platform, true
			g.Carry = func(current *entities.UserSubscription) (int, error) {
				return carriedDays(tx, current, product.Plan.ID, now)
			}
		}
		if order.Days != nil {
			// An upgrade starts the plan now. If the pass its credit came
			// from no longer runs (another upgrade used it first), what was
			// paid is added as days instead, at the plan's worth.
			g.Restart, g.Days = true, *order.Days
			if order.CreditOrderID != nil {
				used, err := creditGone(tx, order, now)
				if err != nil {
					return err
				}
				if used {
					g.Restart, g.Days = false, int(order.Amount/(dayWorth(order)))
				}
			}
		}
		_, _, err := services.GrantSubscription(tx, g, now)
		return err
	case entities.ProductConsumable:
		return services.GrantConsumable(tx, order.UserID, order.Product.ItemType, order.Product.Amount)
	}
	return fmt.Errorf("order %s is of unknown kind %q", order.Number, order.Product.Kind)
}

// revokePass takes back what a refunded web order gave: its days, or what is
// left of its items. Only what the money refunded paid for is taken back:
// an upgrade gives back the days its payment bought (not those its credit
// did), and a pass whose worth an upgrade used as credit takes that credit's
// days off the plan it upgraded to.
func (s *Service) revokePass(tx *gorm.DB, order *entities.Order, now time.Time) error {
	switch order.Product.Kind {
	case entities.ProductSubscription:
		if order.Days != nil {
			return services.ShortenSubscription(tx, order.UserID, int(order.Amount/dayWorth(order)), now)
		}
		var upgrades []entities.Order
		if err := tx.Where("credit_order_id = ? AND status = ?", order.ID, entities.OrderPaid).Find(&upgrades).Error; err != nil {
			return err
		}
		if len(upgrades) > 0 {
			days := 0
			for i := range upgrades {
				days += int(upgrades[i].Credit / dayWorth(&upgrades[i]))
			}
			return services.ShortenSubscription(tx, order.UserID, days, now)
		}
		return services.ShortenSubscription(tx, order.UserID, order.Product.Days, now)
	case entities.ProductConsumable:
		return services.RevokeConsumable(tx, order.UserID, order.Product.ItemType, order.Product.Amount)
	}
	return nil
}

// carriedDays is what is left of a running plan not billed by a store,
// in days of plan: a paid web pass by what its days cost, a promo or an
// admin grant by its plan's price.
func carriedDays(tx *gorm.DB, current *entities.UserSubscription, plan uuid.UUID, now time.Time) (int, error) {
	left := current.ExpiredAt.Sub(now).Hours() / 24
	if left <= 0 {
		return 0, nil
	}
	paid, err := paidPass(tx, current)
	if err != nil {
		return 0, err
	}
	if paid != nil {
		return services.WorthDays(tx, plan, left*dayWorth(paid))
	}
	return services.PlanDays(tx, current.PlanID, plan, int(math.Round(left)))
}

// creditGone reports whether the pass an upgrade's credit came from no
// longer runs: the subscription now comes from some other order.
func creditGone(tx *gorm.DB, order *entities.Order, now time.Time) (bool, error) {
	var sub entities.UserSubscription
	err := tx.Where("user_id = ? AND is_active AND expired_at > ?", order.UserID, now).First(&sub).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return sub.OrderID == nil || *sub.OrderID != *order.CreditOrderID, nil
}

// fromChain reports whether a subscription comes from an order of the store
// subscription originalRef.
func (s *Service) fromChain(tx *gorm.DB, providerID uuid.UUID, originalRef string) func(*entities.UserSubscription) (bool, error) {
	return func(sub *entities.UserSubscription) (bool, error) {
		if sub.Source != entities.SubscriptionPaid || sub.OrderID == nil {
			return false, nil
		}
		var n int64
		err := tx.Model(&entities.Order{}).
			Where("id = ? AND provider_id = ? AND store_original_ref = ?", *sub.OrderID, providerID, originalRef).Count(&n).Error
		return n > 0, err
	}
}

// HandleStoreEvent records what a store reports: purchases and renewals as
// paid orders, refunds and expirations by ending what was bought.
func (s *Service) HandleStoreEvent(ctx context.Context, providerCode string, header http.Header, body []byte) error {
	store, ok := s.registry.Store(providerCode)
	if !ok {
		return ErrUnknownProvider
	}
	provider, err := s.provider(ctx, providerCode)
	if err != nil {
		return err
	}
	e, err := store.ParseNotification(ctx, header, body)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnverified, err)
	}
	return s.record(ctx, provider.ID, e.EventID, string(e.Kind), e.Raw, func(tx *gorm.DB) (outcome, error) {
		switch e.Kind {
		case StorePurchase, StoreRenewal:
			return s.storePurchase(tx, provider, &e)
		case StoreRefund:
			return s.storeRefund(tx, provider, &e)
		case StoreExpiration:
			return s.storeExpiration(tx, provider, &e)
		case StoreCancellation:
			return s.storeRenewal(tx, provider, &e, false)
		case StoreUncancellation:
			return s.storeRenewal(tx, provider, &e, true)
		}
		// Billing issues and product changes change nothing yet: what
		// follows (a renewal, an expiration) comes as its own event.
		order, err := s.storeOrder(tx, provider.ID, e.TransactionID)
		if err != nil || order == nil {
			return outcome{}, err
		}
		return outcome{orderID: &order.ID}, nil
	})
}

func (s *Service) storeOrder(tx *gorm.DB, providerID uuid.UUID, transactionID string) (*entities.Order, error) {
	if transactionID == "" {
		return nil, nil
	}
	var order entities.Order
	err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
		Where("provider_id = ? AND provider_ref = ?", providerID, transactionID).First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &order, err
}

// storeUser is the user an event names, when there is one.
func storeUser(tx *gorm.DB, appUserID string) (*uuid.UUID, error) {
	id, err := uuid.Parse(strings.TrimSpace(appUserID))
	if err != nil {
		return nil, nil
	}
	var n int64
	if err := tx.Model(&entities.User{}).Unscoped().Where("id = ?", id).Count(&n).Error; err != nil || n == 0 {
		return nil, err
	}
	return &id, nil
}

func (s *Service) storePurchase(tx *gorm.DB, provider *entities.PaymentProvider, e *StoreEvent) (outcome, error) {
	if e.TransactionID == "" {
		return ignored("the event has no transaction id"), nil
	}
	if existing, err := s.storeOrder(tx, provider.ID, e.TransactionID); err != nil || existing != nil {
		if existing != nil {
			return outcome{orderID: &existing.ID, err: "ignored: this transaction is already recorded"}, nil
		}
		return outcome{}, err
	}
	userID, err := storeUser(tx, e.AppUserID)
	if err != nil {
		return outcome{}, err
	}
	if userID == nil {
		return ignored("unknown user %q", e.AppUserID), nil
	}
	column := map[entities.Platform]string{entities.PlatformIOS: "apple_product_id", entities.PlatformAndroid: "google_product_id"}[e.Platform]
	if column == "" {
		return ignored("unknown store platform %q", e.Platform), nil
	}
	// Bought is bought: a product switched off since still counts.
	var product entities.Product
	err = tx.Preload("Plan").Where(column+" = ?", e.StoreProductID).First(&product).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ignored("unknown store product %q", e.StoreProductID), nil
	}
	if err != nil {
		return outcome{}, err
	}
	var method entities.PaymentMethod
	err = tx.Joins("JOIN provider_methods pm ON pm.method_id = payment_methods.id AND pm.provider_id = ?", provider.ID).
		Where("payment_methods.method_group = ? AND ? = ANY(payment_methods.platforms)", entities.MethodGroupStore, string(e.Platform)).
		First(&method).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return ignored("no store method of %s for %s", provider.Code, e.Platform), nil
	}
	if err != nil {
		return outcome{}, err
	}

	now := s.now()
	order := &entities.Order{
		UserID: *userID, ProductID: product.ID, Product: snapshot(&product),
		Amount: product.Price, Currency: product.Currency,
		MethodID: method.ID, ProviderID: provider.ID, Platform: e.Platform,
		Status: entities.OrderPaid, ProviderRef: &e.TransactionID,
		IsRenewal: e.Kind == StoreRenewal, Environment: e.Environment, PaidAt: &now,
	}
	if e.Price != nil && e.Currency != "" {
		order.Amount, order.Currency = entities.RoundMoney(*e.Price), strings.ToUpper(e.Currency)
	}
	if e.OriginalTransactionID != "" {
		order.StoreOriginalRef = &e.OriginalTransactionID
	}
	if order.Environment == "" {
		order.Environment = entities.EnvProduction
	}
	fee, err := s.fee(tx, order, nil)
	if err != nil {
		return outcome{}, err
	}
	net := entities.RoundMoney(order.Amount - fee)
	order.Fee, order.Net = &fee, &net
	if err := s.insertOrder(tx, order); err != nil {
		return outcome{}, err
	}
	return outcome{orderID: &order.ID}, s.grant(tx, order, e.PeriodEnd, now)
}

func (s *Service) storeRefund(tx *gorm.DB, provider *entities.PaymentProvider, e *StoreEvent) (outcome, error) {
	order, err := s.storeOrder(tx, provider.ID, e.TransactionID)
	if err != nil {
		return outcome{}, err
	}
	if order == nil {
		return ignored("no order for transaction %q", e.TransactionID), nil
	}
	out := outcome{orderID: &order.ID}
	if !order.Status.CanBecome(entities.OrderRefunded) {
		out.err = fmt.Sprintf("ignored: the order is %s and cannot become refunded", order.Status)
		return out, nil
	}
	now := s.now()
	if err := s.setStatus(tx, order, entities.OrderRefunded, map[string]any{"refunded_at": now}); err != nil {
		return outcome{}, err
	}
	switch order.Product.Kind {
	case entities.ProductSubscription:
		_, err = services.EndSubscription(tx, order.UserID, now, s.storeSubscription(tx, order))
	case entities.ProductConsumable:
		err = services.RevokeConsumable(tx, order.UserID, order.Product.ItemType, order.Product.Amount)
	}
	return out, err
}

// storeSubscription reports whether a subscription comes from the store
// subscription of order (or from order itself).
func (s *Service) storeSubscription(tx *gorm.DB, order *entities.Order) func(*entities.UserSubscription) (bool, error) {
	if order.StoreOriginalRef == nil {
		return func(sub *entities.UserSubscription) (bool, error) {
			return sub.OrderID != nil && *sub.OrderID == order.ID, nil
		}
	}
	return s.fromChain(tx, order.ProviderID, *order.StoreOriginalRef)
}

// storeChainOrder is the latest order of the store subscription an event
// is about, or nil.
func storeChainOrder(tx *gorm.DB, provider *entities.PaymentProvider, e *StoreEvent) (*entities.Order, error) {
	ref := e.OriginalTransactionID
	if ref == "" {
		ref = e.TransactionID
	}
	var order entities.Order
	err := tx.Where("provider_id = ? AND (store_original_ref = ? OR provider_ref = ?)", provider.ID, ref, ref).
		Order("created_at DESC").First(&order).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &order, err
}

// storeRenewal records the user turning a store subscription's renewal off
// (a cancellation: it runs to the period end) or back on.
func (s *Service) storeRenewal(tx *gorm.DB, provider *entities.PaymentProvider, e *StoreEvent, renews bool) (outcome, error) {
	order, err := storeChainOrder(tx, provider, e)
	if err != nil || order == nil {
		if err == nil {
			return ignored("no order for store subscription %q", e.OriginalTransactionID), nil
		}
		return outcome{}, err
	}
	out := outcome{orderID: &order.ID}
	set, err := services.SetRenewal(tx, order.UserID, s.now(), renews, s.storeSubscription(tx, order))
	if err == nil && !set {
		out.err = "ignored: the user's subscription does not come from this store subscription, or has ended"
	}
	return out, err
}

func (s *Service) storeExpiration(tx *gorm.DB, provider *entities.PaymentProvider, e *StoreEvent) (outcome, error) {
	order, err := storeChainOrder(tx, provider, e)
	if err != nil {
		return outcome{}, err
	}
	if order == nil {
		return ignored("no order for store subscription %q", e.OriginalTransactionID), nil
	}
	out := outcome{orderID: &order.ID}
	ended, err := services.EndSubscription(tx, order.UserID, s.now(), s.storeSubscription(tx, order))
	if err == nil && !ended {
		out.err = "ignored: the user's subscription does not come from this store subscription, or has ended"
	}
	return out, err
}

// isUniqueViolation reports whether err is a breach of the unique
// constraint named.
func isUniqueViolation(err error, constraint string) bool {
	return err != nil && strings.Contains(err.Error(), "SQLSTATE 23505") && strings.Contains(err.Error(), constraint)
}
