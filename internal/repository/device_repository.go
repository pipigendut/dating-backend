package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// DeviceSeen is what a signed-in device's requests tell about it.
type DeviceSeen struct {
	At         time.Time
	IP         string
	Platform   entities.Platform // empty when the request did not say
	AppVersion string            // empty when the request did not say
	UserAgent  string
}

type DeviceRepository interface {
	// SignIn records a sign-in (or registration) on a device: it is created
	// or refreshed with everything the app sent, and is signed in again.
	SignIn(ctx context.Context, device *entities.Device) error
	// Get returns one of a user's devices by the app's id for it.
	Get(ctx context.Context, userID uuid.UUID, deviceID string) (*entities.Device, error)
	// Seen records a request from a signed-in device.
	Seen(ctx context.Context, userID uuid.UUID, deviceID string, seen DeviceSeen) error
	// SetPushToken sets (or, with nil, clears) where a signed-in device
	// receives push notifications.
	SetPushToken(ctx context.Context, userID uuid.UUID, deviceID string, token *string) error
	// SignOut signs a device out; it stops receiving push notifications.
	SignOut(ctx context.Context, userID uuid.UUID, deviceID string, at time.Time) error
	// SignOutAll signs out every device of a user.
	SignOutAll(ctx context.Context, userID uuid.UUID, at time.Time) error
	// ForUser lists all of a user's devices: signed-in ones first, then by
	// when they were last seen.
	ForUser(ctx context.Context, userID uuid.UUID) ([]entities.Device, error)
	// PushDevices are a user's signed-in devices that receive push notifications.
	PushDevices(ctx context.Context, userID uuid.UUID) ([]entities.Device, error)
}
