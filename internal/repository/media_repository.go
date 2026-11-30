package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

type MediaRepository interface {
	Create(ctx context.Context, media *entities.Media) error
	GetByID(ctx context.Context, id uuid.UUID) (*entities.Media, error)
	Update(ctx context.Context, media *entities.Media) error
	// SetBlurredPreview stores the media's blurred preview, and nothing else.
	SetBlurredPreview(ctx context.Context, id uuid.UUID, preview string) error
	Delete(ctx context.Context, id uuid.UUID) error
	// ListUnattachedBefore returns media no feature has referenced and that was
	// created before cutoff: abandoned or never-finished uploads.
	ListUnattachedBefore(ctx context.Context, cutoff time.Time, limit int) ([]entities.Media, error)
	// ListOrphanedChatAttachments returns chat attachments attached before
	// cutoff whose message no longer exists (deleted with its conversation).
	ListOrphanedChatAttachments(ctx context.Context, cutoff time.Time, limit int) ([]entities.Media, error)
}
