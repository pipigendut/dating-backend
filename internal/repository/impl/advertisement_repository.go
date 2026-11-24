package impl

import (
	"context"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

type advertisementRepository struct {
	db *gorm.DB
}

func NewAdvertisementRepository(db *gorm.DB) repository.AdvertisementRepository {
	return &advertisementRepository{db: db}
}

func (r *advertisementRepository) GetActiveAds(placement string) ([]entities.Advertisement, error) {
	var ads []entities.Advertisement
	query := r.db.Where("is_active = ?", true)
	if placement != "" {
		query = query.Where("placement = ?", placement)
	}
	err := query.Preload("Media").Order("sort_order ASC").Find(&ads).Error
	return ads, err
}

func (r *advertisementRepository) List(ctx context.Context, placement string, page repository.Page) ([]entities.Advertisement, int64, error) {
	page = page.Normalize()
	q := r.db.WithContext(ctx).Model(&entities.Advertisement{})
	if placement != "" {
		q = q.Where("placement = ?", placement)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var ads []entities.Advertisement
	err := q.Preload("Media").Order("placement ASC, sort_order ASC").Offset(page.Offset()).Limit(page.Size).Find(&ads).Error
	return ads, total, err
}

func (r *advertisementRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.Advertisement, error) {
	var ad entities.Advertisement
	if err := r.db.WithContext(ctx).Preload("Media").First(&ad, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &ad, nil
}

func (r *advertisementRepository) Save(ctx context.Context, ad *entities.Advertisement) error {
	return r.db.WithContext(ctx).Omit("Media", "CreatedAt").Save(ad).Error
}

func (r *advertisementRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&entities.Advertisement{}, "id = ?", id).Error
}
