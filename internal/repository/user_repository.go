package repository

import (
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

type UserRepository interface {
	Create(user *entities.User) error
	GetByID(id uuid.UUID) (*entities.User, error)
	GetByEntityID(entityID uuid.UUID) (*entities.User, error)
	GetWithRelations(id uuid.UUID) (*entities.User, error)
	Update(user *entities.User) error
	GetByEmail(email string) (*entities.User, error)
	GetByEmailUnscoped(email string) (*entities.User, error)
	GetByProvider(provider, providerUserID string) (*entities.User, error)
	LinkProvider(userID uuid.UUID, provider, providerUserID string) error
	CreateWithRelations(user *entities.User) error
	UpdatePremiumStatus(userID uuid.UUID, isPremium bool) error
	// MarkActive records that the user used the app at `at`.
	MarkActive(userID uuid.UUID, at time.Time) error
	Delete(id uuid.UUID) error
	DeletePhoto(photoID uuid.UUID) error
}
