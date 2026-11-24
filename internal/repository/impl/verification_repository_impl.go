package impl

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

type verificationRepository struct {
	db *gorm.DB
}

func NewVerificationRepository(db *gorm.DB) repository.VerificationRepository {
	return &verificationRepository{db: db}
}

func (r *verificationRepository) Create(ctx context.Context, req *entities.VerificationRequest) error {
	return r.db.WithContext(ctx).Create(req).Error
}

func (r *verificationRepository) Latest(ctx context.Context, userID uuid.UUID) (*entities.VerificationRequest, error) {
	var req entities.VerificationRequest
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).Order("created_at DESC").First(&req).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &req, err
}

func (r *verificationRepository) HasPending(ctx context.Context, userID uuid.UUID) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.VerificationRequest{}).
		Where("user_id = ? AND status = ?", userID, entities.VerificationStatusPending).Count(&n).Error
	return n > 0, err
}

func (r *verificationRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.VerificationRequest, error) {
	var req entities.VerificationRequest
	err := r.db.WithContext(ctx).
		Preload("User").
		Preload("User.Photos", func(db *gorm.DB) *gorm.DB { return db.Order("is_main DESC, sort_order ASC") }).
		Preload("User.Photos.Media").
		Preload("SelfieMedia").
		Preload("Reviewer").
		First(&req, "id = ?", id).Error
	if err != nil {
		return nil, err
	}
	return &req, nil
}

func (r *verificationRepository) List(ctx context.Context, f repository.VerificationFilter) ([]entities.VerificationRequest, int64, error) {
	page := f.Page.Normalize()
	q := r.db.WithContext(ctx).Model(&entities.VerificationRequest{})
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Mode != "" {
		q = q.Where("mode = ?", f.Mode)
	}
	if f.UserID != nil {
		q = q.Where("user_id = ?", *f.UserID)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// Oldest first while waiting for review, so nobody is left behind;
	// newest first otherwise.
	order := "created_at DESC"
	if f.Status == entities.VerificationStatusPending {
		order = "created_at ASC"
	}

	var items []entities.VerificationRequest
	err := q.Preload("User").Preload("SelfieMedia").Preload("Reviewer").
		Order(order).Offset(page.Offset()).Limit(page.Size).Find(&items).Error
	return items, total, err
}

func (r *verificationRepository) Decide(ctx context.Context, id uuid.UUID, status entities.VerificationStatus, reviewer *uuid.UUID, note string, at time.Time) (bool, error) {
	decided := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Only a pending request can be decided; the condition makes two admins
		// deciding at the same time safe.
		res := tx.Model(&entities.VerificationRequest{}).
			Where("id = ? AND status = ?", id, entities.VerificationStatusPending).
			Updates(map[string]any{
				"status":      status,
				"reviewed_by": reviewer,
				"reviewed_at": at,
				"review_note": note,
				"updated_at":  at,
			})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil
		}
		decided = true

		if status != entities.VerificationStatusApproved {
			return nil
		}
		return tx.Exec(`UPDATE users SET verified_at = ?, updated_at = ?
			WHERE id = (SELECT user_id FROM verification_requests WHERE id = ?)`, at, at, id).Error
	})
	return decided, err
}

func (r *verificationRepository) RecordAutomatic(ctx context.Context, req *entities.VerificationRequest) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(req).Error; err != nil {
			return err
		}
		if req.Status != entities.VerificationStatusApproved {
			return nil
		}
		at := time.Now()
		if req.ReviewedAt != nil {
			at = *req.ReviewedAt
		}
		return tx.Model(&entities.User{}).Where("id = ?", req.UserID).
			Updates(map[string]any{"verified_at": at, "updated_at": at}).Error
	})
}
