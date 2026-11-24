package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

type EntityRepository interface {
	Create(ctx context.Context, entity *entities.Entity) error
	GetByID(ctx context.Context, id uuid.UUID) (*entities.Entity, error)
	Delete(ctx context.Context, id uuid.UUID) error
	// IsOwnedBy reports whether userID may act as entityID: it is their own
	// profile entity, or the entity of a group they are a member of.
	IsOwnedBy(ctx context.Context, entityID, userID uuid.UUID) (bool, error)
}
