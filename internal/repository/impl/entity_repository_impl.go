package impl

import (
	"context"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

type entityRepository struct {
	db *gorm.DB
}

func NewEntityRepository(db *gorm.DB) repository.EntityRepository {
	return &entityRepository{db: db}
}

func (r *entityRepository) Create(ctx context.Context, entity *entities.Entity) error {
	return r.db.WithContext(ctx).Create(entity).Error
}

func (r *entityRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.Entity, error) {
	var ent entities.Entity
	query := r.db.WithContext(ctx)
	query = ApplyFullUserPreload(query, "User")
	query = ApplyFullUserPreload(query, "Group.Members.User")

	err := query.First(&ent, "id = ?", id).Error
	return &ent, err
}

func (r *entityRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&entities.Entity{}, "id = ?", id).Error
}

func (r *entityRepository) IsOwnedBy(ctx context.Context, entityID, userID uuid.UUID) (bool, error) {
	var owned bool
	err := r.db.WithContext(ctx).Raw(`
		SELECT EXISTS (
			SELECT 1 FROM users WHERE entity_id = ? AND id = ? AND deleted_at IS NULL
		) OR EXISTS (
			SELECT 1 FROM group_members gm
			JOIN groups g ON g.id = gm.group_id
			WHERE g.entity_id = ? AND gm.user_id = ?
		)`, entityID, userID, entityID, userID).Scan(&owned).Error
	return owned, err
}
