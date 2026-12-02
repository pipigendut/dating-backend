package payments

import (
	"context"
	"fmt"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
)

// ExpiryGrace is how long after its deadline a pending order is left for a
// late notification before it is expired.
const ExpiryGrace = 10 * time.Minute

// ExpireOrders settles pending orders past their deadline. Each is first
// checked with its gateway, in case it was paid and the notification got
// lost; one still unpaid there, or whose gateway is no longer configured, is
// marked expired. An order whose charge never completed (no deadline) is
// expired after a day. It returns how many orders it settled; the batch is
// bounded, the next run takes the rest.
func (s *Service) ExpireOrders(ctx context.Context) (int, error) {
	now := s.now()
	var orders []entities.Order
	err := s.db.WithContext(ctx).Preload("Provider").
		Where("status = ? AND (expires_at < ? OR (expires_at IS NULL AND created_at < ?))",
			entities.OrderPending, now.Add(-ExpiryGrace), now.Add(-24*time.Hour)).
		Order("expires_at").Limit(200).Find(&orders).Error
	if err != nil {
		return 0, err
	}
	settled := 0
	for i := range orders {
		ok, err := s.settle(ctx, &orders[i])
		if err != nil {
			logger.ErrorContext(ctx, "expired order not settled", "order", orders[i].Number, "error", err)
			continue
		}
		if ok {
			settled++
		}
	}
	return settled, nil
}

func (s *Service) settle(ctx context.Context, order *entities.Order) (bool, error) {
	if gateway, _, ok := s.registry.Gateway(order.Provider.Code); ok && order.ProviderRef != nil {
		n, err := gateway.Status(ctx, *order.ProviderRef)
		if err != nil {
			return false, fmt.Errorf("status from %s: %w", order.Provider.Code, err)
		}
		if n.Status != entities.OrderPending {
			if n.EventID == "" {
				n.EventID = fmt.Sprintf("status:%s:%s", *order.ProviderRef, n.Status)
			}
			if n.ProviderRef == "" {
				n.ProviderRef = *order.ProviderRef
			}
			return true, s.applyNotification(ctx, order.Provider, n)
		}
	}
	res := s.db.WithContext(ctx).Model(order).Where("status = ?", entities.OrderPending).
		UpdateColumns(map[string]any{"status": entities.OrderExpired, "updated_at": s.now()})
	return res.RowsAffected == 1, res.Error
}
