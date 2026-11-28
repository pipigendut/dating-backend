package impl

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type announcementRepository struct {
	db *gorm.DB
}

func NewAnnouncementRepository(db *gorm.DB) repository.AnnouncementRepository {
	return &announcementRepository{db: db}
}

func (r *announcementRepository) Due(ctx context.Context, userID uuid.UUID, now time.Time) ([]entities.Announcement, error) {
	var out []entities.Announcement
	err := r.db.WithContext(ctx).
		Select("announcements.*").
		Joins("LEFT JOIN announcement_views v ON v.announcement_id = announcements.id AND v.user_id = ?", userID).
		Where("announcements.is_active").
		Where("(announcements.starts_at IS NULL OR announcements.starts_at <= ?)", now).
		Where("(announcements.ends_at IS NULL OR announcements.ends_at > ?)", now).
		Where(`(announcements.frequency = ?
			OR (announcements.frequency = ? AND v.seen_at IS NULL)
			OR (announcements.frequency = ? AND (v.seen_at IS NULL OR v.seen_at <= ?)))`,
			entities.AnnouncementEveryOpen, entities.AnnouncementOnce,
			entities.AnnouncementDaily, now.Add(-24*time.Hour)).
		Where(`(announcements.audience = ?
			OR (announcements.audience = ? AND (SELECT u.created_at FROM users u WHERE u.id = ?) > ?)
			OR (announcements.audience IN (?, ?) AND (announcements.audience = ?) = EXISTS (
				SELECT 1 FROM user_subscriptions s
				WHERE s.user_id = ? AND s.deleted_at IS NULL AND s.is_active AND s.expired_at > ?)))`,
			entities.AnnouncementAll,
			entities.AnnouncementNewUsers, userID, now.AddDate(0, 0, -entities.NewUserDays),
			entities.AnnouncementFree, entities.AnnouncementPremium, entities.AnnouncementPremium,
			userID, now).
		Preload("Media").
		Order("announcements.priority DESC, announcements.created_at DESC, announcements.id").
		Find(&out).Error
	return out, err
}

func (r *announcementRepository) MarkSeen(ctx context.Context, announcementID, userID uuid.UUID, seenAt time.Time) error {
	view := entities.AnnouncementView{AnnouncementID: announcementID, UserID: userID, SeenAt: seenAt}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "announcement_id"}, {Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"seen_at"}),
	}).Create(&view).Error
}

func (r *announcementRepository) List(ctx context.Context, page repository.Page) ([]entities.Announcement, int64, error) {
	db := r.db.WithContext(ctx)
	var total int64
	if err := db.Model(&entities.Announcement{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page = page.Normalize()
	var out []entities.Announcement
	err := db.Preload("Media").Order("created_at DESC, id").Offset(page.Offset()).Limit(page.Size).Find(&out).Error
	return out, total, err
}

func (r *announcementRepository) Get(ctx context.Context, id uuid.UUID) (*entities.Announcement, error) {
	var a entities.Announcement
	if err := r.db.WithContext(ctx).Preload("Media").First(&a, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &a, nil
}

func (r *announcementRepository) ViewCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int64, error) {
	counts := make(map[uuid.UUID]int64, len(ids))
	if len(ids) == 0 {
		return counts, nil
	}
	var rows []struct {
		AnnouncementID uuid.UUID
		Count          int64
	}
	err := r.db.WithContext(ctx).Model(&entities.AnnouncementView{}).
		Select("announcement_id, count(*) AS count").
		Where("announcement_id IN ?", ids).
		Group("announcement_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		counts[row.AnnouncementID] = row.Count
	}
	return counts, nil
}

func (r *announcementRepository) Create(ctx context.Context, a *entities.Announcement) error {
	return r.db.WithContext(ctx).Omit("Media").Create(a).Error
}

func (r *announcementRepository) Update(ctx context.Context, a *entities.Announcement) error {
	return r.db.WithContext(ctx).Omit("Media", "CreatedAt").Select("*").Updates(a).Error
}

func (r *announcementRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&entities.Announcement{}, "id = ?", id).Error
}
