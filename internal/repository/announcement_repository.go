package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// AnnouncementRepository stores announcements and who has seen them.
type AnnouncementRepository interface {
	// Due returns the announcements to show the user at now, with their
	// images: active, in their period, for the user's audience and allowed
	// by their frequency; highest priority first, then newest.
	Due(ctx context.Context, userID uuid.UUID, now time.Time) ([]entities.Announcement, error)
	// MarkSeen records that the user saw the announcement at seenAt.
	MarkSeen(ctx context.Context, announcementID, userID uuid.UUID, seenAt time.Time) error

	// List returns announcements, newest first, with their images.
	List(ctx context.Context, page Page) ([]entities.Announcement, int64, error)
	// Get returns an announcement with its image, or gorm.ErrRecordNotFound.
	Get(ctx context.Context, id uuid.UUID) (*entities.Announcement, error)
	// ViewCounts returns how many users have seen each of the announcements;
	// those nobody has seen are left out.
	ViewCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int64, error)
	Create(ctx context.Context, a *entities.Announcement) error
	Update(ctx context.Context, a *entities.Announcement) error
	// Delete removes an announcement and its views.
	Delete(ctx context.Context, id uuid.UUID) error
}
