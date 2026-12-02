package adminsvc

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/payments"
	"github.com/pipigendut/dating-backend/internal/repository"
)

// PaymentService lets admins choose which provider handles each payment
// method, switch providers and methods on and off, and read the ledger.
type PaymentService struct {
	payments *payments.Service
	media    mediaStore
	auditor  *Auditor
}

func NewPaymentService(p *payments.Service, media mediaStore, auditor *Auditor) *PaymentService {
	return &PaymentService{payments: p, media: media, auditor: auditor}
}

// adminError puts the payments rules' errors in the dashboard's terms.
func adminError(err error) error {
	switch {
	case errors.Is(err, payments.ErrNotFound):
		return fmt.Errorf("%w: %w", ErrNotFound, err)
	case errors.Is(err, payments.ErrNotConfigured), errors.Is(err, payments.ErrProviderInactive),
		errors.Is(err, payments.ErrProviderInUse):
		return fmt.Errorf("%w: %w", ErrConflict, err)
	case errors.Is(err, payments.ErrProviderUnsupported), errors.Is(err, payments.ErrProviderRequired),
		errors.Is(err, payments.ErrInvalidFee):
		return fmt.Errorf("%w: %w", ErrValidation, err)
	}
	return err
}

func (s *PaymentService) Providers(ctx context.Context) ([]payments.ProviderInfo, error) {
	return s.payments.Providers(ctx)
}

// SetProviderActive switches a provider on (only when configured) or off
// (only when no active method uses it).
func (s *PaymentService) SetProviderActive(ctx context.Context, actor Actor, id uuid.UUID, active bool) (*entities.PaymentProvider, error) {
	p, err := s.payments.SetProviderActive(ctx, id, active)
	if err != nil {
		return nil, adminError(err)
	}
	s.auditor.Record(ctx, actor, ActionPaymentProviderUpdate, "payment_provider", id.String(), map[string]any{"code": p.Code, "is_active": active})
	return p, nil
}

// MethodView is a method as the dashboard shows it.
type MethodView struct {
	payments.MethodInfo
	// IconURL is where the method's icon loads from; empty without one.
	IconURL string
}

func (s *PaymentService) Methods(ctx context.Context) ([]MethodView, error) {
	methods, err := s.payments.AdminMethods(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]MethodView, 0, len(methods))
	for _, m := range methods {
		v := MethodView{MethodInfo: m}
		if m.Icon != nil {
			v.IconURL = s.media.MediaURL(m.Icon)
		}
		out = append(out, v)
	}
	return out, nil
}

// SetMethodIcon sets a method's icon to an upload for payment method icons,
// or removes it (nil). The icon it replaces is deleted.
func (s *PaymentService) SetMethodIcon(ctx context.Context, actor Actor, id uuid.UUID, mediaID *uuid.UUID) error {
	if mediaID != nil {
		if _, err := s.media.AttachForAdmin(ctx, *mediaID, entities.MediaPurposePaymentMethodIcon); err != nil {
			return fmt.Errorf("%w: %w", ErrValidation, err)
		}
	}
	m, previous, err := s.payments.SetMethodIcon(ctx, id, mediaID)
	if err != nil {
		return adminError(err)
	}
	if previous != nil {
		if err := s.media.Delete(ctx, previous); err != nil {
			logger.ErrorContext(ctx, "replaced payment method icon not deleted", "media_id", previous.ID, "error", err)
		}
	}
	s.auditor.Record(ctx, actor, ActionPaymentMethodUpdate, "payment_method", id.String(), map[string]any{"code": m.Code, "icon_media_id": mediaID})
	return nil
}

// SetMethod picks the provider of a method and switches it on or off.
func (s *PaymentService) SetMethod(ctx context.Context, actor Actor, id uuid.UUID, providerID *uuid.UUID, active bool) (*entities.PaymentMethod, error) {
	m, err := s.payments.SetMethod(ctx, id, providerID, active)
	if err != nil {
		return nil, adminError(err)
	}
	details := map[string]any{"code": m.Code, "is_active": active, "provider_id": providerID}
	if m.Provider != nil {
		details["provider"] = m.Provider.Code
	}
	s.auditor.Record(ctx, actor, ActionPaymentMethodUpdate, "payment_method", id.String(), details)
	return m, nil
}

// SetProviderFee sets what a provider charges for a method.
func (s *PaymentService) SetProviderFee(ctx context.Context, actor Actor, methodID, providerID uuid.UUID, flat, percent float64) error {
	pm, err := s.payments.SetProviderFee(ctx, methodID, providerID, flat, percent)
	if err != nil {
		return adminError(err)
	}
	s.auditor.Record(ctx, actor, ActionPaymentMethodUpdate, "payment_method", methodID.String(), map[string]any{
		"provider": pm.Provider.Code, "fee_flat": pm.FeeFlat, "fee_percent": pm.FeePercent,
	})
	return nil
}

func (s *PaymentService) Orders(ctx context.Context, f payments.OrderFilter, page repository.Page) ([]entities.Order, int64, error) {
	return s.payments.AdminOrders(ctx, f, page)
}

func (s *PaymentService) EachOrder(ctx context.Context, f payments.OrderFilter, fn func(*entities.Order) error) error {
	return s.payments.EachOrder(ctx, f, fn)
}

func (s *PaymentService) Order(ctx context.Context, id uuid.UUID) (*entities.Order, []entities.PaymentEvent, error) {
	o, events, err := s.payments.AdminOrder(ctx, id)
	return o, events, adminError(err)
}

// MaxReportDays bounds a report's period.
const MaxReportDays = 400

func (s *PaymentService) Report(ctx context.Context, from, to time.Time, loc *time.Location) (*payments.Report, error) {
	if !from.Before(to) {
		return nil, fmt.Errorf("%w: the period must end after it starts", ErrValidation)
	}
	if to.Sub(from) > MaxReportDays*24*time.Hour {
		return nil, fmt.Errorf("%w: at most %d days at a time", ErrValidation, MaxReportDays)
	}
	return s.payments.Report(ctx, from, to, loc)
}
