package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

type AdvertisementRepository interface {
	GetActiveAds(placement string) ([]entities.Advertisement, error)

	// Dashboard management
	List(ctx context.Context, placement string, page Page) ([]entities.Advertisement, int64, error)
	GetByID(ctx context.Context, id uuid.UUID) (*entities.Advertisement, error)
	Save(ctx context.Context, ad *entities.Advertisement) error
	Delete(ctx context.Context, id uuid.UUID) error
}
