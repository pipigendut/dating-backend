package repository

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// VerificationFilter narrows a list of verification requests.
type VerificationFilter struct {
	Status entities.VerificationStatus // empty: any
	Mode   entities.VerificationMode   // empty: any
	UserID *uuid.UUID
	// Selfie narrows by whether the selfie is still stored: "kept" or "deleted".
	Selfie string
	Page   Page
}

type VerificationRepository interface {
	Create(ctx context.Context, req *entities.VerificationRequest) error
	// Latest returns the user's most recent request, or nil.
	Latest(ctx context.Context, userID uuid.UUID) (*entities.VerificationRequest, error)
	HasPending(ctx context.Context, userID uuid.UUID) (bool, error)
	// GetByID loads a request with its user (and profile photos), selfie and reviewer.
	GetByID(ctx context.Context, id uuid.UUID) (*entities.VerificationRequest, error)
	List(ctx context.Context, filter VerificationFilter) ([]entities.VerificationRequest, int64, error)
	// Decide moves a pending request to approved or rejected and, when
	// approved, marks the user verified, in one transaction. It returns false
	// when the request was no longer pending (already decided by someone else).
	Decide(ctx context.Context, id uuid.UUID, status entities.VerificationStatus, reviewer *uuid.UUID, note string, at time.Time) (bool, error)
	// RecordAutomatic stores a request decided by the library and, when it
	// passed, marks the user verified, in one transaction.
	RecordAutomatic(ctx context.Context, req *entities.VerificationRequest) error
	// DeleteSelfie detaches the selfie of a decided request and deletes its
	// media row, in one transaction, and returns the media so the caller can
	// remove the stored object. It returns ErrVerificationSelfieNotDecided for
	// a pending request and ErrVerificationSelfieGone when it is already deleted.
	DeleteSelfie(ctx context.Context, id uuid.UUID, adminID *uuid.UUID, at time.Time) (*entities.Media, error)
}

var (
	ErrVerificationSelfieNotDecided = errors.New("the request is still pending")
	ErrVerificationSelfieGone       = errors.New("the selfie is already deleted")
)
