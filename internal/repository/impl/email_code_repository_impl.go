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

type emailCodeRepository struct{ db *gorm.DB }

func NewEmailCodeRepository(db *gorm.DB) repository.EmailCodeRepository {
	return &emailCodeRepository{db: db}
}

func (r *emailCodeRepository) Create(ctx context.Context, code *entities.EmailCode, pruneBefore time.Time) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("email = ? AND purpose = ? AND created_at < ?", code.Email, code.Purpose, pruneBefore).Delete(&entities.EmailCode{}).Error; err != nil {
			return err
		}
		return tx.Create(code).Error
	})
}

func (r *emailCodeRepository) Latest(ctx context.Context, email string, purpose entities.EmailCodePurpose) (*entities.EmailCode, error) {
	var code entities.EmailCode
	err := r.db.WithContext(ctx).Where("email = ? AND purpose = ?", email, purpose).Order("created_at DESC").First(&code).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &code, err
}

func (r *emailCodeRepository) CountSince(ctx context.Context, email string, purpose entities.EmailCodePurpose, since time.Time) (int64, error) {
	var count int64
	err := r.db.WithContext(ctx).
		Model(&entities.EmailCode{}).
		Where("email = ? AND purpose = ? AND created_at >= ?", email, purpose, since).
		Count(&count).Error
	return count, err
}

func (r *emailCodeRepository) CountAttempt(ctx context.Context, id uuid.UUID, max int) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.EmailCode{}).
		Where("id = ? AND attempts < ?", id, max).
		UpdateColumn("attempts", gorm.Expr("attempts + 1"))
	return res.RowsAffected == 1, res.Error
}

func (r *emailCodeRepository) Consume(ctx context.Context, id uuid.UUID) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.EmailCode{}).
		Where("id = ? AND consumed_at IS NULL", id).
		UpdateColumn("consumed_at", time.Now())
	return res.RowsAffected == 1, res.Error
}
