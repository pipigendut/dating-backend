package impl

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

type mediaRepository struct {
	db *gorm.DB
}

func NewMediaRepository(db *gorm.DB) repository.MediaRepository {
	return &mediaRepository{db: db}
}

func (r *mediaRepository) Create(ctx context.Context, media *entities.Media) error {
	return r.db.WithContext(ctx).Create(media).Error
}

func (r *mediaRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.Media, error) {
	var media entities.Media
	if err := r.db.WithContext(ctx).First(&media, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &media, nil
}

func (r *mediaRepository) Update(ctx context.Context, media *entities.Media) error {
	return r.db.WithContext(ctx).Save(media).Error
}

func (r *mediaRepository) SetBlurredPreview(ctx context.Context, id uuid.UUID, preview string) error {
	return r.db.WithContext(ctx).Model(&entities.Media{}).Where("id = ?", id).Update("blurred_preview", preview).Error
}

func (r *mediaRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&entities.Media{}, "id = ?", id).Error
}

func (r *mediaRepository) ListUnattachedBefore(ctx context.Context, cutoff time.Time, limit int) ([]entities.Media, error) {
	var media []entities.Media
	err := r.db.WithContext(ctx).
		Where("attached_at IS NULL AND created_at < ?", cutoff).
		Order("created_at ASC").
		Limit(limit).
		Find(&media).Error
	return media, err
}

func (r *mediaRepository) ListOrphanedChatAttachments(ctx context.Context, cutoff time.Time, limit int) ([]entities.Media, error) {
	var media []entities.Media
	err := r.db.WithContext(ctx).
		Where("purpose = ? AND attached_at IS NOT NULL AND attached_at < ?", entities.MediaPurposeChatAttachment, cutoff).
		Where("NOT EXISTS (SELECT 1 FROM messages WHERE messages.media_id = media.id)").
		Order("created_at ASC").
		Limit(limit).
		Find(&media).Error
	return media, err
}
