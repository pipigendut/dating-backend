package adminsvc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

var logger = logging.Component("admin")

// sessionRevoker ends an app user's sessions.
type sessionRevoker interface {
	RevokeAllUserTokens(userID uuid.UUID) error
	RevokeDeviceTokens(deviceID uuid.UUID) error
}

// userDevices are the installs an app user signed in on.
type userDevices interface {
	ForUser(ctx context.Context, userID uuid.UUID) ([]entities.Device, error)
	SignOut(ctx context.Context, userID uuid.UUID, deviceID string, at time.Time) error
	SignOutAll(ctx context.Context, userID uuid.UUID, at time.Time) error
}

// socketDisconnecter closes an app user's live connections.
type socketDisconnecter interface {
	DisconnectUser(userID uuid.UUID)
}

// UserService is the dashboard's view of app users.
type UserService struct {
	backoffice repository.BackofficeRepository
	catalog    repository.CatalogRepository
	sessions   sessionRevoker
	devices    userDevices
	sockets    socketDisconnecter
	auditor    *Auditor
	now        func() time.Time
}

func NewUserService(backoffice repository.BackofficeRepository, catalog repository.CatalogRepository, sessions sessionRevoker, devices userDevices, sockets socketDisconnecter, auditor *Auditor) *UserService {
	return &UserService{backoffice: backoffice, catalog: catalog, sessions: sessions, devices: devices, sockets: sockets, auditor: auditor, now: time.Now}
}

func (s *UserService) List(ctx context.Context, filter repository.AdminUserFilter) ([]entities.User, int64, error) {
	return s.backoffice.ListUsers(ctx, filter)
}

func (s *UserService) Get(ctx context.Context, id uuid.UUID) (*entities.User, error) {
	user, err := s.backoffice.GetUser(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: user", ErrNotFound)
	}
	return user, err
}

// Blocks returns the block activity around a user: who they blocked and who
// blocked them. Many people blocking someone is a signal worth reviewing.
func (s *UserService) Blocks(ctx context.Context, id uuid.UUID) (repository.UserBlocks, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return repository.UserBlocks{}, err
	}
	return s.backoffice.UserBlocks(ctx, id)
}

// Devices lists the installs a user signed in on, signed in or not.
func (s *UserService) Devices(ctx context.Context, id uuid.UUID) ([]entities.Device, error) {
	if _, err := s.Get(ctx, id); err != nil {
		return nil, err
	}
	return s.devices.ForUser(ctx, id)
}

// SignOutDevice signs a user out on one device (e.g. a phone they lost): its
// sessions end and it gets no more push notifications. Their other devices
// stay signed in. An access token it already has works until it expires (at
// most 15 minutes) but cannot be renewed.
func (s *UserService) SignOutDevice(ctx context.Context, actor Actor, userID, deviceRowID uuid.UUID) error {
	devices, err := s.Devices(ctx, userID)
	if err != nil {
		return err
	}
	var device *entities.Device
	for i := range devices {
		if devices[i].ID == deviceRowID {
			device = &devices[i]
		}
	}
	if device == nil {
		return fmt.Errorf("%w: device", ErrNotFound)
	}
	if device.SignedOutAt != nil {
		return nil
	}
	if err := s.sessions.RevokeDeviceTokens(device.ID); err != nil {
		return err
	}
	if err := s.devices.SignOut(ctx, userID, device.DeviceID, s.now()); err != nil {
		return err
	}
	s.auditor.Record(ctx, actor, ActionUserDeviceSignOut, "user", userID.String(), map[string]any{
		"device": device.DeviceID, "platform": device.Platform, "name": device.DeviceName,
	})
	return nil
}

// Ban blocks a user: their sessions are revoked, live sockets closed, and they
// cannot sign in again until unbanned. An access token already issued stays
// valid until it expires (at most 15 minutes) but cannot be renewed.
func (s *UserService) Ban(ctx context.Context, actor Actor, id uuid.UUID, reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		return fmt.Errorf("%w: a reason is required", ErrValidation)
	}
	if err := s.setBan(ctx, id, true, reason); err != nil {
		return err
	}
	if err := s.sessions.RevokeAllUserTokens(id); err != nil {
		logger.ErrorContext(ctx, "banned user sessions not revoked", "user_id", id, "error", err)
	}
	if err := s.devices.SignOutAll(ctx, id, s.now()); err != nil {
		logger.ErrorContext(ctx, "banned user devices not signed out", "user_id", id, "error", err)
	}
	if s.sockets != nil {
		s.sockets.DisconnectUser(id)
	}
	s.auditor.Record(ctx, actor, ActionUserBan, "user", id.String(), map[string]any{"reason": reason})
	return nil
}

func (s *UserService) Unban(ctx context.Context, actor Actor, id uuid.UUID) error {
	if err := s.setBan(ctx, id, false, ""); err != nil {
		return err
	}
	s.auditor.Record(ctx, actor, ActionUserUnban, "user", id.String(), nil)
	return nil
}

func (s *UserService) setBan(ctx context.Context, id uuid.UUID, banned bool, reason string) error {
	err := s.backoffice.SetUserBan(ctx, id, banned, reason, s.now())
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("%w: user", ErrNotFound)
	}
	return err
}

// GrantSubscription gives a user a plan for a number of days from now.
func (s *UserService) GrantSubscription(ctx context.Context, actor Actor, userID, planID uuid.UUID, days int) error {
	if days < 1 || days > 3650 {
		return fmt.Errorf("%w: days must be between 1 and 3650", ErrValidation)
	}
	if _, err := s.Get(ctx, userID); err != nil {
		return err
	}
	plan, err := s.catalog.GetPlan(ctx, planID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return fmt.Errorf("%w: plan does not exist", ErrValidation)
	}
	if err != nil {
		return err
	}
	until := s.now().AddDate(0, 0, days)
	if err := s.backoffice.GrantSubscription(ctx, userID, planID, until); err != nil {
		return err
	}
	s.auditor.Record(ctx, actor, ActionUserGrantSub, "user", userID.String(), map[string]any{
		"plan": plan.Name, "days": days, "until": until,
	})
	return nil
}

// ConsumableTypes are the items an admin can give.
var ConsumableTypes = []string{"boost", "crush"}

// GrantConsumable adds boosts or crushes; a negative amount removes them.
func (s *UserService) GrantConsumable(ctx context.Context, actor Actor, userID uuid.UUID, itemType string, amount int) error {
	itemType = strings.ToLower(strings.TrimSpace(itemType))
	valid := false
	for _, t := range ConsumableTypes {
		valid = valid || t == itemType
	}
	if !valid {
		return fmt.Errorf("%w: item_type must be one of %v", ErrValidation, ConsumableTypes)
	}
	if amount == 0 || amount > 1000 || amount < -1000 {
		return fmt.Errorf("%w: amount must be between -1000 and 1000 and not zero", ErrValidation)
	}
	if _, err := s.Get(ctx, userID); err != nil {
		return err
	}
	if err := s.backoffice.GrantConsumable(ctx, userID, itemType, amount); err != nil {
		return err
	}
	s.auditor.Record(ctx, actor, ActionUserGrantItem, "user", userID.String(), map[string]any{"item_type": itemType, "amount": amount})
	return nil
}
