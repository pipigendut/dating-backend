package repository

import (
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// SessionRepository keeps refresh tokens. Each belongs to a device (the
// device row's id), so a device can be signed out on its own.
type SessionRepository interface {
	CreateRefreshToken(token *entities.RefreshToken) error
	GetRefreshTokenByHash(hash string) (*entities.RefreshToken, error)
	RevokeRefreshToken(id uuid.UUID) error
	// RevokeDeviceTokens revokes the tokens of one device.
	RevokeDeviceTokens(deviceID uuid.UUID) error
	RevokeAllUserTokens(userID uuid.UUID) error
}
