package impl

import (
	"context"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type blockRepository struct {
	db *gorm.DB
}

func NewBlockRepository(db *gorm.DB) repository.BlockRepository {
	return &blockRepository{db: db}
}

func (r *blockRepository) Create(ctx context.Context, blockerUserID, blockedEntityID uuid.UUID) error {
	block := &entities.UserBlock{ID: uuid.New(), BlockerUserID: blockerUserID, BlockedEntityID: blockedEntityID}
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(block).Error
}

func (r *blockRepository) Delete(ctx context.Context, blockerUserID, blockedEntityID uuid.UUID) (bool, error) {
	res := r.db.WithContext(ctx).
		Where("blocker_user_id = ? AND blocked_entity_id = ?", blockerUserID, blockedEntityID).
		Delete(&entities.UserBlock{})
	return res.RowsAffected > 0, res.Error
}

func (r *blockRepository) List(ctx context.Context, blockerUserID uuid.UUID) ([]entities.UserBlock, error) {
	var blocks []entities.UserBlock
	err := r.db.WithContext(ctx).
		Preload("BlockedEntity.User.Photos.Media").
		Preload("BlockedEntity.Group.Members.User.Photos.Media").
		Where("blocker_user_id = ?", blockerUserID).
		Order("created_at DESC").
		Find(&blocks).Error
	return blocks, err
}

func (r *blockRepository) Exists(ctx context.Context, blockerUserID, blockedEntityID uuid.UUID) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.UserBlock{}).
		Where("blocker_user_id = ? AND blocked_entity_id = ?", blockerUserID, blockedEntityID).
		Count(&n).Error
	return n > 0, err
}

func (r *blockRepository) Between(ctx context.Context, a, b uuid.UUID) (bool, error) {
	var blocked bool
	err := r.db.WithContext(ctx).Raw("SELECT entities_blocked(?, ?)", a, b).Scan(&blocked).Error
	return blocked, err
}

func (r *blockRepository) HiddenFrom(ctx context.Context, userID, entityID uuid.UUID) (bool, error) {
	var hidden bool
	err := r.db.WithContext(ctx).Raw(
		"SELECT COALESCE((SELECT entities_blocked(u.entity_id, ?) FROM users u WHERE u.id = ?), false)", entityID, userID,
	).Scan(&hidden).Error
	return hidden, err
}
