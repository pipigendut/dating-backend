package payments

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ProviderInfo is a provider as the dashboard shows it.
type ProviderInfo struct {
	entities.PaymentProvider
	// Configured: the server has the provider's credentials.
	Configured bool
	// ActiveMethods counts the active methods it handles.
	ActiveMethods int64
}

// Providers lists every provider.
func (s *Service) Providers(ctx context.Context) ([]ProviderInfo, error) {
	var providers []entities.PaymentProvider
	if err := s.db.WithContext(ctx).Order("kind, name").Find(&providers).Error; err != nil {
		return nil, err
	}
	counts := map[uuid.UUID]int64{}
	var rows []struct {
		ProviderID uuid.UUID
		N          int64
	}
	if err := s.db.WithContext(ctx).Model(&entities.PaymentMethod{}).Select("provider_id, count(*) AS n").
		Where("is_active").Group("provider_id").Scan(&rows).Error; err != nil {
		return nil, err
	}
	for _, r := range rows {
		counts[r.ProviderID] = r.N
	}
	out := make([]ProviderInfo, 0, len(providers))
	for _, p := range providers {
		out = append(out, ProviderInfo{PaymentProvider: p, Configured: s.registry.Configured(p.Code, p.Kind), ActiveMethods: counts[p.ID]})
	}
	return out, nil
}

// SetProviderActive switches a provider on or off. It goes on only when
// configured, and off only when no active method uses it.
func (s *Service) SetProviderActive(ctx context.Context, id uuid.UUID, active bool) (*entities.PaymentProvider, error) {
	var p entities.PaymentProvider
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&p, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if active && !s.registry.Configured(p.Code, p.Kind) {
			return ErrNotConfigured
		}
		if !active {
			// SetMethod holds a shared lock on the provider, so no method can be
			// switched onto it between this count and the update.
			var n int64
			if err := tx.Model(&entities.PaymentMethod{}).Where("provider_id = ? AND is_active", id).Count(&n).Error; err != nil {
				return err
			}
			if n > 0 {
				return ErrProviderInUse
			}
		}
		p.IsActive = active
		return tx.Model(&p).UpdateColumns(map[string]any{"is_active": active, "updated_at": s.now()}).Error
	})
	if err != nil {
		return nil, err
	}
	return &p, nil
}

// Support is a provider supporting a method, as the method's dropdown
// offers it.
type Support struct {
	entities.ProviderMethod
	Configured bool
}

// MethodInfo is a method with the providers that support it.
type MethodInfo struct {
	entities.PaymentMethod
	Supports []Support
}

// AdminMethods lists every method with its supporting providers and fees.
func (s *Service) AdminMethods(ctx context.Context) ([]MethodInfo, error) {
	var methods []entities.PaymentMethod
	if err := s.db.WithContext(ctx).Preload("Provider").Preload("Icon").Order("sort_order, code").Find(&methods).Error; err != nil {
		return nil, err
	}
	var supports []entities.ProviderMethod
	if err := s.db.WithContext(ctx).Preload("Provider").Find(&supports).Error; err != nil {
		return nil, err
	}
	byMethod := map[uuid.UUID][]Support{}
	for _, sp := range supports {
		byMethod[sp.MethodID] = append(byMethod[sp.MethodID], Support{ProviderMethod: sp, Configured: s.registry.Configured(sp.Provider.Code, sp.Provider.Kind)})
	}
	out := make([]MethodInfo, 0, len(methods))
	for _, m := range methods {
		out = append(out, MethodInfo{PaymentMethod: m, Supports: byMethod[m.ID]})
	}
	return out, nil
}

// SetMethod picks the provider handling a method and switches it on or off.
// The provider must support the method; to be active, the method needs a
// provider that is active and configured.
func (s *Service) SetMethod(ctx context.Context, id uuid.UUID, providerID *uuid.UUID, active bool) (*entities.PaymentMethod, error) {
	var m entities.PaymentMethod
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&m, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if providerID != nil {
			var p entities.PaymentProvider
			// Shared lock: the provider cannot be switched off meanwhile.
			err := tx.Clauses(clause.Locking{Strength: "SHARE"}).First(&p, "id = ?", *providerID).Error
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrProviderUnsupported
			}
			if err != nil {
				return err
			}
			var n int64
			if err := tx.Model(&entities.ProviderMethod{}).Where("provider_id = ? AND method_id = ?", p.ID, m.ID).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				return ErrProviderUnsupported
			}
			if active && !p.IsActive {
				return ErrProviderInactive
			}
			if active && !s.registry.Configured(p.Code, p.Kind) {
				return ErrNotConfigured
			}
		} else if active {
			return ErrProviderRequired
		}
		m.ProviderID, m.IsActive = providerID, active
		return tx.Model(&m).UpdateColumns(map[string]any{"provider_id": providerID, "is_active": active, "updated_at": s.now()}).Error
	})
	if err != nil {
		return nil, err
	}
	return &m, s.db.WithContext(ctx).Preload("Provider").First(&m, "id = ?", id).Error
}

// SetMethodIcon sets a method's icon (nil: none) and returns the icon it
// replaced, if any.
func (s *Service) SetMethodIcon(ctx context.Context, id uuid.UUID, mediaID *uuid.UUID) (*entities.PaymentMethod, *entities.Media, error) {
	var m entities.PaymentMethod
	var previous *entities.Media
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE", Table: clause.Table{Name: clause.CurrentTable}}).Preload("Icon").First(&m, "id = ?", id).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return ErrNotFound
			}
			return err
		}
		if m.Icon != nil && (mediaID == nil || *mediaID != m.Icon.ID) {
			previous = m.Icon
		}
		m.IconMediaID, m.Icon = mediaID, nil
		return tx.Model(&m).UpdateColumns(map[string]any{"icon_media_id": mediaID, "updated_at": s.now()}).Error
	})
	if err != nil {
		return nil, nil, err
	}
	return &m, previous, nil
}

// buyer loads who placed an order, as the dashboard names them.
func buyer(db *gorm.DB) *gorm.DB {
	return db.Unscoped().Select("id", "full_name", "email")
}

// SetProviderFee sets what a provider charges for a method: a flat amount
// plus a percentage of the order. It is the estimate recorded on orders
// whose provider does not report its fee.
func (s *Service) SetProviderFee(ctx context.Context, methodID, providerID uuid.UUID, flat, percent float64) (*entities.ProviderMethod, error) {
	if flat < 0 || flat >= 1e12 || percent < 0 || percent >= 100 {
		return nil, ErrInvalidFee
	}
	var pm entities.ProviderMethod
	err := s.db.WithContext(ctx).Preload("Provider").Where("method_id = ? AND provider_id = ?", methodID, providerID).First(&pm).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	pm.FeeFlat, pm.FeePercent = entities.RoundMoney(flat), percent
	err = s.db.WithContext(ctx).Model(&entities.ProviderMethod{}).
		Where("method_id = ? AND provider_id = ?", methodID, providerID).
		UpdateColumns(map[string]any{"fee_flat": pm.FeeFlat, "fee_percent": pm.FeePercent}).Error
	return &pm, err
}

// OrderFilter narrows the admin's list of orders. Empty fields match all;
// the dates bound created_at, To exclusive.
type OrderFilter struct {
	Status     entities.OrderStatus
	ProviderID *uuid.UUID
	MethodID   *uuid.UUID
	ProductID  *uuid.UUID
	UserID     *uuid.UUID
	Platform   entities.Platform
	From       *time.Time
	To         *time.Time
	// Number matches an order number exactly.
	Number string
}

func (f OrderFilter) apply(q *gorm.DB) *gorm.DB {
	if f.Status != "" {
		q = q.Where("orders.status = ?", f.Status)
	}
	if f.ProviderID != nil {
		q = q.Where("orders.provider_id = ?", *f.ProviderID)
	}
	if f.MethodID != nil {
		q = q.Where("orders.method_id = ?", *f.MethodID)
	}
	if f.ProductID != nil {
		q = q.Where("orders.product_id = ?", *f.ProductID)
	}
	if f.UserID != nil {
		q = q.Where("orders.user_id = ?", *f.UserID)
	}
	if f.Platform != "" {
		q = q.Where("orders.platform = ?", f.Platform)
	}
	if f.From != nil {
		q = q.Where("orders.created_at >= ?", *f.From)
	}
	if f.To != nil {
		q = q.Where("orders.created_at < ?", *f.To)
	}
	if f.Number != "" {
		q = q.Where("orders.number = ?", f.Number)
	}
	return q
}

// AdminOrders lists orders, newest first.
func (s *Service) AdminOrders(ctx context.Context, f OrderFilter, page repository.Page) ([]entities.Order, int64, error) {
	page = page.Normalize()
	q := f.apply(s.db.WithContext(ctx).Model(&entities.Order{}))
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var orders []entities.Order
	err := q.Preload("Method").Preload("Provider").Preload("User", buyer).Order("orders.created_at DESC").Offset(page.Offset()).Limit(page.Size).Find(&orders).Error
	return orders, total, err
}

// EachOrder calls fn for every order matching f, newest first, a batch at a
// time, for exports.
func (s *Service) EachOrder(ctx context.Context, f OrderFilter, fn func(*entities.Order) error) error {
	const batch = 500
	for offset := 0; ; offset += batch {
		var orders []entities.Order
		err := f.apply(s.db.WithContext(ctx).Model(&entities.Order{})).Preload("Method").Preload("Provider").Preload("User", buyer).
			Order("orders.created_at DESC, orders.id").Offset(offset).Limit(batch).Find(&orders).Error
		if err != nil {
			return err
		}
		for i := range orders {
			if err := fn(&orders[i]); err != nil {
				return err
			}
		}
		if len(orders) < batch {
			return nil
		}
	}
}

// AdminOrder is one order with every notification about it, oldest first.
func (s *Service) AdminOrder(ctx context.Context, id uuid.UUID) (*entities.Order, []entities.PaymentEvent, error) {
	var order entities.Order
	err := s.db.WithContext(ctx).Preload("Method").Preload("Provider").Preload("User", buyer).First(&order, "id = ?", id).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil, ErrNotFound
	}
	if err != nil {
		return nil, nil, err
	}
	var events []entities.PaymentEvent
	err = s.db.WithContext(ctx).Where("order_id = ?", id).Order("received_at").Find(&events).Error
	return &order, events, err
}
