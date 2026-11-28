package impl

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type backofficeRepository struct {
	db *gorm.DB
}

func NewBackofficeRepository(db *gorm.DB) repository.BackofficeRepository {
	return &backofficeRepository{db: db}
}

func (r *backofficeRepository) ListUsers(ctx context.Context, f repository.AdminUserFilter) ([]entities.User, int64, error) {
	page := f.Page.Normalize()
	q := r.db.WithContext(ctx).Model(&entities.User{})
	if s := strings.TrimSpace(f.Search); s != "" {
		like := "%" + strings.ToLower(s) + "%"
		q = q.Where("lower(full_name) LIKE ? OR lower(email) LIKE ?", like, like)
	}
	if f.Status != "" {
		q = q.Where("status = ?", f.Status)
	}
	if f.Verified != nil {
		if *f.Verified {
			q = q.Where("verified_at IS NOT NULL")
		} else {
			q = q.Where("verified_at IS NULL")
		}
	}
	if f.Premium != nil {
		q = q.Where("is_premium = ?", *f.Premium)
	}

	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var users []entities.User
	err := q.
		Preload("Photos", "is_main = TRUE").
		Preload("Photos.Media").
		Order("created_at DESC").Offset(page.Offset()).Limit(page.Size).
		Find(&users).Error
	return users, total, err
}

func (r *backofficeRepository) GetUser(ctx context.Context, id uuid.UUID) (*entities.User, error) {
	var user entities.User
	err := ApplyFullUserPreload(r.db.WithContext(ctx), "").
		Preload("Devices").
		First(&user, "id = ?", id).Error
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (r *backofficeRepository) SetUserBan(ctx context.Context, id uuid.UUID, banned bool, reason string, at time.Time) error {
	updates := map[string]any{"updated_at": at}
	if banned {
		updates["status"] = entities.UserStatusBanned
		updates["banned_at"] = at
		updates["ban_reason"] = reason
	} else {
		updates["status"] = entities.UserStatusActive
		updates["banned_at"] = nil
		updates["ban_reason"] = ""
	}
	res := r.db.WithContext(ctx).Model(&entities.User{}).Where("id = ?", id).Updates(updates)
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

func (r *backofficeRepository) GrantSubscription(ctx context.Context, userID, planID uuid.UUID, until time.Time) error {
	now := time.Now()
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		sub := entities.UserSubscription{UserID: userID, PlanID: planID, StartedAt: now, ExpiredAt: until, IsActive: true, Source: entities.SubscriptionAdmin}
		// One subscription row per user: replace plan and period.
		if err := tx.Clauses(clause.OnConflict{
			Columns:   []clause.Column{{Name: "user_id"}},
			DoUpdates: clause.AssignmentColumns([]string{"plan_id", "started_at", "expired_at", "is_active", "source", "promotion_id", "deleted_at", "updated_at"}),
		}).Create(&sub).Error; err != nil {
			return err
		}
		return tx.Model(&entities.User{}).Where("id = ?", userID).
			Updates(map[string]any{"is_premium": true, "updated_at": now}).Error
	})
}

func (r *backofficeRepository) GrantConsumable(ctx context.Context, userID uuid.UUID, itemType string, amount int) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		row := entities.UserConsumable{UserID: userID, ItemType: itemType, Amount: max(amount, 0)}
		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "user_id"}, {Name: "item_type"}},
			DoUpdates: clause.Assignments(map[string]any{
				// Never below zero when removing.
				"amount":     gorm.Expr("GREATEST(user_consumables.amount + ?, 0)", amount),
				"updated_at": time.Now(),
			}),
		}).Create(&row).Error; err != nil {
			return err
		}
		return nil
	})
}

func (r *backofficeRepository) ListUserSubscriptions(ctx context.Context, activeOnly bool, page repository.Page) ([]entities.UserSubscription, int64, error) {
	page = page.Normalize()
	q := r.db.WithContext(ctx).Model(&entities.UserSubscription{})
	if activeOnly {
		q = q.Where("is_active = TRUE AND expired_at > ?", time.Now())
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var subs []entities.UserSubscription
	err := q.Preload("Plan").Order("started_at DESC").Offset(page.Offset()).Limit(page.Size).Find(&subs).Error
	return subs, total, err
}

func (r *backofficeRepository) Overview(ctx context.Context, since time.Time) (repository.OverviewStats, error) {
	var s repository.OverviewStats
	err := r.db.WithContext(ctx).Raw(`
		SELECT
			(SELECT count(*) FROM users WHERE deleted_at IS NULL)                                        AS total_users,
			(SELECT count(*) FROM users WHERE deleted_at IS NULL AND created_at >= @since)               AS new_users,
			(SELECT count(*) FROM users WHERE deleted_at IS NULL AND last_active_at >= @since)           AS active_users,
			(SELECT count(*) FROM users WHERE deleted_at IS NULL AND verified_at IS NOT NULL)            AS verified_users,
			(SELECT count(*) FROM users WHERE deleted_at IS NULL AND status = 'banned')                  AS banned_users,
			(SELECT count(*) FROM user_subscriptions WHERE deleted_at IS NULL AND is_active AND expired_at > now()) AS active_subscriptions,
			(SELECT count(*) FROM matches)                                                                AS matches,
			(SELECT count(*) FROM matches WHERE created_at >= @since)                                     AS new_matches,
			(SELECT count(*) FROM messages WHERE deleted_at IS NULL)                                      AS messages,
			(SELECT count(*) FROM messages WHERE deleted_at IS NULL AND created_at >= @since)             AS new_messages,
			(SELECT count(*) FROM verification_requests WHERE status = 'pending')                        AS pending_verifications
	`, map[string]any{"since": since}).Scan(&s).Error
	return s, err
}

func (r *backofficeRepository) SignupsPerDay(ctx context.Context, since time.Time) ([]repository.SignupsPerDay, error) {
	var rows []repository.SignupsPerDay
	err := r.db.WithContext(ctx).Raw(`
		SELECT day::date AS day, count(u.id) AS count
		FROM generate_series(date_trunc('day', CAST(@since AS timestamptz)), date_trunc('day', now()), interval '1 day') AS day
		LEFT JOIN users u ON u.deleted_at IS NULL AND date_trunc('day', u.created_at) = day
		GROUP BY day ORDER BY day
	`, map[string]any{"since": since}).Scan(&rows).Error
	return rows, err
}

func (r *backofficeRepository) ListMedia(ctx context.Context, f repository.MediaFilter) ([]entities.Media, int64, error) {
	page := f.Page.Normalize()
	q := r.db.WithContext(ctx).Model(&entities.Media{}).Where("status = ?", entities.MediaStatusReady)
	if f.Purpose != "" {
		q = q.Where("purpose = ?", f.Purpose)
	}
	if f.Kind != "" {
		q = q.Where("kind = ?", f.Kind)
	}
	if f.OwnerID != nil {
		q = q.Where("owner_id = ?", *f.OwnerID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var media []entities.Media
	err := q.Order("created_at DESC").Offset(page.Offset()).Limit(page.Size).Find(&media).Error
	return media, total, err
}

func (r *backofficeRepository) DetachMedia(ctx context.Context, mediaID uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Unscoped().Where("media_id = ?", mediaID).Delete(&entities.Photo{}).Error; err != nil {
			return err
		}
		if err := tx.Model(&entities.Message{}).Where("media_id = ?", mediaID).Update("media_id", nil).Error; err != nil {
			return err
		}
		return tx.Model(&entities.Advertisement{}).Where("media_id = ?", mediaID).Update("media_id", nil).Error
	})
}

// ---------------------------------------------------------------------------

type catalogRepository struct {
	db *gorm.DB
}

func NewCatalogRepository(db *gorm.DB) repository.CatalogRepository {
	return &catalogRepository{db: db}
}

func (r *catalogRepository) ListPlans(ctx context.Context) ([]entities.SubscriptionPlan, error) {
	var plans []entities.SubscriptionPlan
	err := r.db.WithContext(ctx).Preload("Prices").Preload("Features").Order("rank DESC, name ASC").Find(&plans).Error
	return plans, err
}

func (r *catalogRepository) GetPlan(ctx context.Context, id uuid.UUID) (*entities.SubscriptionPlan, error) {
	var plan entities.SubscriptionPlan
	if err := r.db.WithContext(ctx).Preload("Prices").Preload("Features").First(&plan, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &plan, nil
}

func (r *catalogRepository) SavePlan(ctx context.Context, plan *entities.SubscriptionPlan) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Prices", "Features", "CreatedAt").Save(plan).Error; err != nil {
			return err
		}
		if err := tx.Where("plan_id = ?", plan.ID).Delete(&entities.SubscriptionPrice{}).Error; err != nil {
			return err
		}
		if err := tx.Where("plan_id = ?", plan.ID).Delete(&entities.SubscriptionPlanFeature{}).Error; err != nil {
			return err
		}
		for i := range plan.Prices {
			plan.Prices[i].ID = uuid.Nil
			plan.Prices[i].PlanID = plan.ID
		}
		for i := range plan.Features {
			plan.Features[i].ID = uuid.Nil
			plan.Features[i].PlanID = plan.ID
		}
		if len(plan.Prices) > 0 {
			if err := tx.Create(&plan.Prices).Error; err != nil {
				return err
			}
		}
		if len(plan.Features) > 0 {
			if err := tx.Create(&plan.Features).Error; err != nil {
				return err
			}
		}
		return nil
	})
}

func (r *catalogRepository) ListPackages(ctx context.Context) ([]entities.ConsumablePackage, error) {
	var pkgs []entities.ConsumablePackage
	err := r.db.WithContext(ctx).Order("item_type ASC, amount ASC").Find(&pkgs).Error
	return pkgs, err
}

func (r *catalogRepository) GetPackage(ctx context.Context, id uuid.UUID) (*entities.ConsumablePackage, error) {
	var pkg entities.ConsumablePackage
	if err := r.db.WithContext(ctx).First(&pkg, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &pkg, nil
}

func (r *catalogRepository) SavePackage(ctx context.Context, pkg *entities.ConsumablePackage) error {
	return r.db.WithContext(ctx).Omit("CreatedAt").Save(pkg).Error
}

func (r *catalogRepository) DeletePackage(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&entities.ConsumablePackage{}, "id = ?", id).Error
}

func (r *backofficeRepository) UserBlocks(ctx context.Context, userID uuid.UUID) (repository.UserBlocks, error) {
	var out repository.UserBlocks
	db := r.db.WithContext(ctx)
	err := db.Raw(`
		SELECT b.blocked_entity_id AS entity_id, e.type AS entity_type, u.id AS user_id,
		       COALESCE(u.full_name, g.name, '') AS name, b.created_at
		FROM user_blocks b
		JOIN entities e ON e.id = b.blocked_entity_id
		LEFT JOIN users u ON u.entity_id = e.id
		LEFT JOIN groups g ON g.entity_id = e.id
		WHERE b.blocker_user_id = ?
		ORDER BY b.created_at DESC`, userID).Scan(&out.Blocked).Error
	if err != nil {
		return out, err
	}
	err = db.Raw(`
		SELECT b.blocker_user_id AS user_id, bu.full_name AS name, COALESCE(g.name, '') AS group_name, b.created_at
		FROM user_blocks b
		JOIN users bu ON bu.id = b.blocker_user_id
		LEFT JOIN users u ON u.entity_id = b.blocked_entity_id
		LEFT JOIN groups g ON g.entity_id = b.blocked_entity_id
		WHERE u.id = @user
		   OR g.id IN (SELECT gm.group_id FROM group_members gm WHERE gm.user_id = @user)
		ORDER BY b.created_at DESC`, sql.Named("user", userID)).Scan(&out.BlockedBy).Error
	return out, err
}
