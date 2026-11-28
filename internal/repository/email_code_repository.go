package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// EmailCodeRepository stores the one-time codes emailed to addresses.
type EmailCodeRepository interface {
	// Replace stores code as the only one of its email and purpose.
	Replace(ctx context.Context, code *entities.EmailCode) error
	// Latest returns the latest code of an email and purpose, or nil.
	Latest(ctx context.Context, email string, purpose entities.EmailCodePurpose) (*entities.EmailCode, error)
	// CountAttempt records a wrong guess unless the code already had max;
	// false means it had.
	CountAttempt(ctx context.Context, id uuid.UUID, max int) (bool, error)
	// Consume marks a code used; false when it already was.
	Consume(ctx context.Context, id uuid.UUID) (bool, error)
}
