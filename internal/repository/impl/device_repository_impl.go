package impl

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type deviceRepo struct {
	db *gorm.DB
}

func NewDeviceRepository(db *gorm.DB) repository.DeviceRepository {
	return &deviceRepo{db: db}
}

func (r *deviceRepo) SignIn(ctx context.Context, device *entities.Device) error {
	device.SignedOutAt = nil
	// Returning the row's own id: an existing device keeps it.
	return r.db.WithContext(ctx).Clauses(
		clause.OnConflict{
			Columns: []clause.Column{{Name: "user_id"}, {Name: "device_id"}},
			DoUpdates: clause.AssignmentColumns([]string{
				"platform", "device_name", "device_model", "os_version", "app_version", "user_agent",
				"fcm_token", "last_ip", "last_login_at", "last_seen_at", "signed_out_at", "updated_at",
			}),
		},
		clause.Returning{Columns: []clause.Column{{Name: "id"}}},
	).Create(device).Error
}

func (r *deviceRepo) Get(ctx context.Context, userID uuid.UUID, deviceID string) (*entities.Device, error) {
	var device entities.Device
	err := r.db.WithContext(ctx).Where("user_id = ? AND device_id = ?", userID, deviceID).First(&device).Error
	if err != nil {
		return nil, err
	}
	return &device, nil
}

func (r *deviceRepo) Seen(ctx context.Context, userID uuid.UUID, deviceID string, seen repository.DeviceSeen) error {
	// UpdateColumns: activity is not an edit, so updated_at stays.
	cols := map[string]any{"last_seen_at": seen.At, "last_ip": seen.IP, "user_agent": seen.UserAgent}
	if seen.Platform != "" {
		cols["platform"] = seen.Platform
	}
	if seen.AppVersion != "" {
		cols["app_version"] = seen.AppVersion
	}
	return r.signedIn(ctx, userID, deviceID).UpdateColumns(cols).Error
}

func (r *deviceRepo) SetPushToken(ctx context.Context, userID uuid.UUID, deviceID string, token *string) error {
	res := r.signedIn(ctx, userID, deviceID).Update("fcm_token", token)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *deviceRepo) SignOut(ctx context.Context, userID uuid.UUID, deviceID string, at time.Time) error {
	return r.signedIn(ctx, userID, deviceID).
		Updates(map[string]any{"signed_out_at": at, "fcm_token": nil}).Error
}

func (r *deviceRepo) SignOutAll(ctx context.Context, userID uuid.UUID, at time.Time) error {
	return r.db.WithContext(ctx).Model(&entities.Device{}).
		Where("user_id = ? AND signed_out_at IS NULL", userID).
		Updates(map[string]any{"signed_out_at": at, "fcm_token": nil}).Error
}

func (r *deviceRepo) ForUser(ctx context.Context, userID uuid.UUID) ([]entities.Device, error) {
	devices := []entities.Device{}
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).
		Order("signed_out_at IS NOT NULL, last_seen_at DESC").
		Find(&devices).Error
	return devices, err
}

func (r *deviceRepo) PushDevices(ctx context.Context, userID uuid.UUID) ([]entities.Device, error) {
	devices := []entities.Device{}
	// Only accounts that are still here and not banned.
	err := r.db.WithContext(ctx).
		Joins("JOIN users u ON u.id = devices.user_id AND u.deleted_at IS NULL AND u.status <> ?", entities.UserStatusBanned).
		Where("devices.user_id = ? AND devices.signed_out_at IS NULL AND devices.fcm_token IS NOT NULL AND devices.fcm_token <> ''", userID).
		Find(&devices).Error
	return devices, err
}

func (r *deviceRepo) signedIn(ctx context.Context, userID uuid.UUID, deviceID string) *gorm.DB {
	return r.db.WithContext(ctx).Model(&entities.Device{}).
		Where("user_id = ? AND device_id = ? AND signed_out_at IS NULL", userID, deviceID)
}
