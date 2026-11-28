package impl

import (
	"context"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

type promotionRepository struct {
	db *gorm.DB
}

func NewPromotionRepository(db *gorm.DB) repository.PromotionRepository {
	return &promotionRepository{db: db}
}

func (r *promotionRepository) List(ctx context.Context, page repository.Page) ([]repository.PromotionRow, int64, error) {
	db := r.db.WithContext(ctx)
	var total int64
	if err := db.Model(&entities.Promotion{}).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page = page.Normalize()
	var rows []repository.PromotionRow
	err := db.Raw(`
		SELECT p.*,
		       (SELECT count(*) FROM promotion_redemptions r WHERE r.promotion_id = p.id) AS redemption_count,
		       (SELECT count(*) FROM promo_codes c WHERE c.promotion_id = p.id) AS code_count
		FROM promotions p
		ORDER BY p.created_at DESC, p.id
		LIMIT ? OFFSET ?`, page.Size, page.Offset()).Scan(&rows).Error
	return rows, total, err
}

func (r *promotionRepository) Get(ctx context.Context, id uuid.UUID) (*entities.Promotion, error) {
	var p entities.Promotion
	err := r.db.WithContext(ctx).
		Preload("Rewards", func(db *gorm.DB) *gorm.DB { return db.Order("created_at, id") }).
		Preload("Rewards.Plan").
		Preload("Codes", func(db *gorm.DB) *gorm.DB { return db.Order("created_at DESC, code") }).
		First(&p, "id = ?", id).Error
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (r *promotionRepository) CountRedemptions(ctx context.Context, promotionID uuid.UUID) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.PromotionRedemption{}).Where("promotion_id = ?", promotionID).Count(&n).Error
	return n, err
}

func (r *promotionRepository) CodeRedemptionCounts(ctx context.Context, promotionID uuid.UUID) (map[uuid.UUID]int64, error) {
	var rows []struct {
		PromoCodeID uuid.UUID
		Count       int64
	}
	err := r.db.WithContext(ctx).Model(&entities.PromotionRedemption{}).
		Select("promo_code_id, count(*) AS count").
		Where("promotion_id = ? AND promo_code_id IS NOT NULL", promotionID).
		Group("promo_code_id").Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	counts := make(map[uuid.UUID]int64, len(rows))
	for _, row := range rows {
		counts[row.PromoCodeID] = row.Count
	}
	return counts, nil
}

func (r *promotionRepository) Create(ctx context.Context, p *entities.Promotion) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// gorm inserts the column default (true) for is_active = false, so it
		// is written again.
		active := p.IsActive
		if err := tx.Omit("Rewards", "Codes").Create(p).Error; err != nil {
			return err
		}
		p.IsActive = active
		if err := tx.Model(&entities.Promotion{}).Where("id = ?", p.ID).UpdateColumn("is_active", active).Error; err != nil {
			return err
		}
		return createRewards(tx, p)
	})
}

func (r *promotionRepository) Update(ctx context.Context, p *entities.Promotion) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&entities.Promotion{}).Where("id = ?", p.ID).Updates(map[string]any{
			"name": p.Name, "description": p.Description, "starts_at": p.StartsAt, "ends_at": p.EndsAt,
			"is_active": p.IsActive, "max_total": p.MaxTotal, "max_per_user": p.MaxPerUser, "updated_at": p.UpdatedAt,
		}).Error; err != nil {
			return err
		}
		if err := tx.Where("promotion_id = ?", p.ID).Delete(&entities.PromotionReward{}).Error; err != nil {
			return err
		}
		return createRewards(tx, p)
	})
}

func createRewards(tx *gorm.DB, p *entities.Promotion) error {
	for i := range p.Rewards {
		p.Rewards[i].ID = uuid.Nil
		p.Rewards[i].PromotionID = p.ID
	}
	if len(p.Rewards) == 0 {
		return nil
	}
	return tx.Omit("Plan").Create(&p.Rewards).Error
}

func (r *promotionRepository) ExistingCodes(ctx context.Context, codes []string) ([]string, error) {
	var taken []string
	if len(codes) == 0 {
		return taken, nil
	}
	err := r.db.WithContext(ctx).Model(&entities.PromoCode{}).Where("code IN ?", codes).Pluck("code", &taken).Error
	return taken, err
}

func (r *promotionRepository) CreateCodes(ctx context.Context, codes []entities.PromoCode) error {
	if len(codes) == 0 {
		return nil
	}
	return r.db.WithContext(ctx).CreateInBatches(&codes, 500).Error
}

func (r *promotionRepository) GetCode(ctx context.Context, id uuid.UUID) (*entities.PromoCode, error) {
	var code entities.PromoCode
	if err := r.db.WithContext(ctx).First(&code, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &code, nil
}

func (r *promotionRepository) UpdateCode(ctx context.Context, code *entities.PromoCode) error {
	return r.db.WithContext(ctx).Model(code).Select("is_active", "max_redemptions", "updated_at").Updates(code).Error
}

func (r *promotionRepository) ListRedemptions(ctx context.Context, promotionID uuid.UUID, page repository.Page) ([]repository.PromotionRedemptionRow, int64, error) {
	db := r.db.WithContext(ctx)
	var total int64
	if err := db.Model(&entities.PromotionRedemption{}).Where("promotion_id = ?", promotionID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page = page.Normalize()
	var rows []repository.PromotionRedemptionRow
	err := db.Raw(`
		SELECT r.id, r.user_id, COALESCE(u.full_name, '') AS user_name, c.code, r.rewards, r.created_at
		FROM promotion_redemptions r
		LEFT JOIN users u ON u.id = r.user_id
		LEFT JOIN promo_codes c ON c.id = r.promo_code_id
		WHERE r.promotion_id = ?
		ORDER BY r.created_at DESC, r.id
		LIMIT ? OFFSET ?`, promotionID, page.Size, page.Offset()).Scan(&rows).Error
	return rows, total, err
}
