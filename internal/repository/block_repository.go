package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// BlockRepository stores who blocked whom.
type BlockRepository interface {
	// Create records a block; blocking the same entity again is a no-op.
	Create(ctx context.Context, blockerUserID, blockedEntityID uuid.UUID) error
	// Delete removes a block and reports whether there was one.
	Delete(ctx context.Context, blockerUserID, blockedEntityID uuid.UUID) (bool, error)
	// List returns the user's blocks, newest first, with the blocked user or
	// group loaded.
	List(ctx context.Context, blockerUserID uuid.UUID) ([]entities.UserBlock, error)
	// Exists reports whether the user blocked this exact entity.
	Exists(ctx context.Context, blockerUserID, blockedEntityID uuid.UUID) (bool, error)
	// Between reports whether entities a and b must not see each other.
	Between(ctx context.Context, a, b uuid.UUID) (bool, error)
	// HiddenFrom reports whether entityID must not be shown to userID (as
	// themselves, i.e. their own profile entity).
	HiddenFrom(ctx context.Context, userID, entityID uuid.UUID) (bool, error)
}
