package services

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

var ErrAnnouncementNotFound = errors.New("announcement not found")

// AnnouncementService shows app users the announcements written in the
// dashboard. They are news, not ads: plans that hide ads do not hide them.
type AnnouncementService struct {
	repo repository.AnnouncementRepository
	now  func() time.Time
}

func NewAnnouncementService(repo repository.AnnouncementRepository) *AnnouncementService {
	return &AnnouncementService{repo: repo, now: time.Now}
}

// Due returns what to show the user now, in the order to show it.
func (s *AnnouncementService) Due(ctx context.Context, userID uuid.UUID) ([]entities.Announcement, error) {
	return s.repo.Due(ctx, userID, s.now())
}

// MarkSeen records that the user was shown the announcement. Repeating it
// only moves the time it was last seen.
func (s *AnnouncementService) MarkSeen(ctx context.Context, userID, announcementID uuid.UUID) error {
	if _, err := s.repo.Get(ctx, announcementID); errors.Is(err, gorm.ErrRecordNotFound) {
		return ErrAnnouncementNotFound
	} else if err != nil {
		return err
	}
	return s.repo.MarkSeen(ctx, announcementID, userID, s.now())
}
