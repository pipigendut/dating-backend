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
	// LinkProvider adds a sign-in provider account to a user. A link the
	// provider account still has to a deleted user is moved to this one.
	LinkProvider(userID uuid.UUID, provider, providerUserID, email string) error
	ListProviders(userID uuid.UUID) ([]entities.AuthProvider, error)
	UnlinkProvider(userID uuid.UUID, provider string) error
	// SetPassword replaces the user's password hash.
	SetPassword(userID uuid.UUID, hash string) error
	CreateWithRelations(user *entities.User) error
	// MarkActive records that the user used the app at `at`.
	MarkActive(userID uuid.UUID, at time.Time) error
	Delete(id uuid.UUID) error
	DeletePhoto(photoID uuid.UUID) error
}
