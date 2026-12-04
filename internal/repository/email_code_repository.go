package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// EmailCodeRepository stores the one-time codes emailed to addresses.
type EmailCodeRepository interface {
	// Create stores a new code and removes rows of the same email and purpose
	// older than pruneBefore (outside the daily limit window).
	Create(ctx context.Context, code *entities.EmailCode, pruneBefore time.Time) error
	// Latest returns the latest code of an email and purpose, or nil.
	Latest(ctx context.Context, email string, purpose entities.EmailCodePurpose) (*entities.EmailCode, error)
	// CountSince returns how many codes were created for email and purpose at or after since.
	CountSince(ctx context.Context, email string, purpose entities.EmailCodePurpose, since time.Time) (int64, error)
	// CountAttempt records a wrong guess unless the code already had max;
	// false means it had.
	CountAttempt(ctx context.Context, id uuid.UUID, max int) (bool, error)
	// Consume marks a code used; false when it already was.
	Consume(ctx context.Context, id uuid.UUID) (bool, error)
}
