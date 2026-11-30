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
	// GetByUsername finds the account that is not deleted with this
	// (normalized) username.
	GetByUsername(name string) (*entities.User, error)
	// UsernameTaken reports whether an account that is not deleted has name.
	UsernameTaken(name string) (bool, error)
	GetByProvider(provider, providerUserID string) (*entities.User, error)
	// LinkProvider adds a sign-in provider account to a user.
	LinkProvider(userID uuid.UUID, provider, providerUserID, email string) error
	ListProviders(userID uuid.UUID) ([]entities.AuthProvider, error)
	UnlinkProvider(userID uuid.UUID, provider string) error
	// SetPassword replaces the user's password hash.
	SetPassword(userID uuid.UUID, hash string) error
	CreateWithRelations(user *entities.User) error
	// MarkActive records that the user used the app at `at`.
	MarkActive(userID uuid.UUID, at time.Time) error
	// Anonymize deletes an account in one transaction: its email (free to
	// register again), username (free to take), password, name, bio, date of birth, location and
	// profile details are wiped; its photos, interests, languages, notification
	// settings, Google and Apple links, devices, sessions and pending email
	// codes are deleted; the row stays soft-deleted for the messages, reports,
	// blocks, orders and verification requests that point at it. It returns
	// the media of the deleted photos, for the caller to delete.
	Anonymize(id uuid.UUID) (photoMedia []uuid.UUID, err error)
	DeletePhoto(photoID uuid.UUID) error
}
