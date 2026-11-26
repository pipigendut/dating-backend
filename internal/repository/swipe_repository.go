package repository

import (
	"context"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

type SwipeRepository interface {
	CreateSwipe(ctx context.Context, swipe *entities.Swipe) error
	GetMatch(ctx context.Context, entity1ID, entity2ID uuid.UUID) (*entities.Match, error)
	GetLikesSent(ctx context.Context, entityIDs []uuid.UUID, limit, offset, expiryHours int) ([]entities.Swipe, error)
	// GetLikesYou and CountLikesYou return the likes and crushes the entities
	// received. A like shows once it is delayMinutes old; a crush at once.
	GetLikesYou(ctx context.Context, entityIDs []uuid.UUID, limit, offset, expiryHours, delayMinutes int) ([]entities.Swipe, error)
	CountLikesYou(ctx context.Context, entityIDs []uuid.UUID, expiryHours, delayMinutes int) (int64, error)
	// LikeStands reports whether liker still likes (or crushes) target and
	// they have not matched: a delayed notification about it still applies.
	LikeStands(ctx context.Context, likerEntityID, targetEntityID uuid.UUID) (bool, error)
	DeleteMatch(ctx context.Context, entity1ID, entity2ID uuid.UUID) error
	DeleteSwipe(ctx context.Context, swiperEntityID, targetEntityID uuid.UUID) error
}
