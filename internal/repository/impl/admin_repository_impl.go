package impl

import (
	"context"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

type adminRepository struct {
	db *gorm.DB
}

func NewAdminRepository(db *gorm.DB) repository.AdminRepository {
	return &adminRepository{db: db}
}

func (r *adminRepository) withRole(ctx context.Context) *gorm.DB {
	return r.db.WithContext(ctx).Preload("Role").Preload("Role.Permissions")
}

func (r *adminRepository) GetByEmail(ctx context.Context, email string) (*entities.Admin, error) {
	var admin entities.Admin
	err := r.withRole(ctx).First(&admin, "lower(email) = ?", strings.ToLower(strings.TrimSpace(email))).Error
	if err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *adminRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.Admin, error) {
	var admin entities.Admin
	if err := r.withRole(ctx).First(&admin, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &admin, nil
}

func (r *adminRepository) List(ctx context.Context, search string, page repository.Page) ([]entities.Admin, int64, error) {
	page = page.Normalize()
	q := r.db.WithContext(ctx).Model(&entities.Admin{})
	if s := strings.TrimSpace(search); s != "" {
		like := "%" + strings.ToLower(s) + "%"
		q = q.Where("lower(email) LIKE ? OR lower(name) LIKE ?", like, like)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var admins []entities.Admin
	err := q.Preload("Role").Order("created_at ASC").Offset(page.Offset()).Limit(page.Size).Find(&admins).Error
	return admins, total, err
}

func (r *adminRepository) Create(ctx context.Context, admin *entities.Admin) error {
	return r.db.WithContext(ctx).Omit("Role").Create(admin).Error
}

func (r *adminRepository) Update(ctx context.Context, admin *entities.Admin) error {
	// The 2FA columns are only written by the methods below.
	return r.db.WithContext(ctx).Omit("Role", "CreatedAt", "TOTPSecret", "TOTPEnabledAt", "TOTPLastStep").Save(admin).Error
}

func (r *adminRepository) CountActiveSuper(ctx context.Context) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.Admin{}).
		Joins("JOIN roles ON roles.id = admins.role_id").
		Where("admins.is_active = TRUE AND roles.is_super = TRUE").
		Count(&n).Error
	return n, err
}

func (r *adminRepository) CreateSession(ctx context.Context, session *entities.AdminSession) error {
	return r.db.WithContext(ctx).Create(session).Error
}

func (r *adminRepository) GetSessionByHash(ctx context.Context, tokenHash string) (*entities.AdminSession, error) {
	var s entities.AdminSession
	if err := r.db.WithContext(ctx).First(&s, "token_hash = ?", tokenHash).Error; err != nil {
		return nil, err
	}
	return &s, nil
}

func (r *adminRepository) RevokeSession(ctx context.Context, id uuid.UUID, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.AdminSession{}).
		Where("id = ? AND revoked_at IS NULL", id).
		Updates(map[string]any{"revoked_at": at, "updated_at": at})
	return res.RowsAffected > 0, res.Error
}

func (r *adminRepository) ListActiveSessions(ctx context.Context, adminID uuid.UUID, now time.Time) ([]entities.AdminSession, error) {
	var sessions []entities.AdminSession
	err := r.db.WithContext(ctx).
		Where("admin_id = ? AND revoked_at IS NULL AND ended_at IS NULL AND expires_at > ?", adminID, now).
		Order("created_at DESC").
		Find(&sessions).Error
	return sessions, err
}

// endSessions ends the sessions matching where/args: every row of them gets
// ended_at, and rows still usable also get revoked_at so their refresh token
// stops working. It returns how many of them were still open.
func (r *adminRepository) endSessions(ctx context.Context, at time.Time, where string, args ...any) (int64, error) {
	var open int64
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&entities.AdminSession{}).
			Where(where, args...).
			Where("revoked_at IS NULL AND ended_at IS NULL AND expires_at > ?", at).
			Distinct("family_id").Count(&open).Error; err != nil {
			return err
		}
		return tx.Model(&entities.AdminSession{}).
			Where(where, args...).
			Where("ended_at IS NULL").
			Updates(map[string]any{
				"ended_at":   at,
				"revoked_at": gorm.Expr("COALESCE(revoked_at, ?)", at),
				"updated_at": at,
			}).Error
	})
	return open, err
}

func (r *adminRepository) EndSession(ctx context.Context, adminID, familyID uuid.UUID, at time.Time) (bool, error) {
	n, err := r.endSessions(ctx, at, "admin_id = ? AND family_id = ?", adminID, familyID)
	return n > 0, err
}

func (r *adminRepository) EndAllSessions(ctx context.Context, adminID, keep uuid.UUID, at time.Time) (int64, error) {
	return r.endSessions(ctx, at, "admin_id = ? AND family_id <> ?", adminID, keep)
}

func (r *adminRepository) IsSessionEnded(ctx context.Context, familyID uuid.UUID) (bool, error) {
	var ended bool
	err := r.db.WithContext(ctx).Raw(
		"SELECT EXISTS (SELECT 1 FROM admin_sessions WHERE family_id = ? AND ended_at IS NOT NULL)", familyID,
	).Scan(&ended).Error
	return ended, err
}

func (r *adminRepository) SetPendingTOTP(ctx context.Context, adminID uuid.UUID, previous, encryptedSecret string) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.Admin{}).
		Where("id = ? AND totp_enabled_at IS NULL AND COALESCE(totp_secret, '') = ?", adminID, previous).
		Updates(map[string]any{"totp_secret": encryptedSecret, "totp_last_step": nil})
	return res.RowsAffected > 0, res.Error
}

func (r *adminRepository) EnableTOTP(ctx context.Context, adminID uuid.UUID, at time.Time, recoveryCodeHashes []string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&entities.Admin{}).Where("id = ?", adminID).Update("totp_enabled_at", at).Error; err != nil {
			return err
		}
		return replaceRecoveryCodes(tx, adminID, recoveryCodeHashes)
	})
}

func (r *adminRepository) ClaimTOTPStep(ctx context.Context, adminID uuid.UUID, step int64) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.Admin{}).
		Where("id = ? AND (totp_last_step IS NULL OR totp_last_step < ?)", adminID, step).
		Update("totp_last_step", step)
	return res.RowsAffected > 0, res.Error
}

func (r *adminRepository) UseRecoveryCode(ctx context.Context, adminID uuid.UUID, codeHash string, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.AdminRecoveryCode{}).
		Where("admin_id = ? AND code_hash = ? AND used_at IS NULL", adminID, codeHash).
		Update("used_at", at)
	return res.RowsAffected > 0, res.Error
}

func (r *adminRepository) ReplaceRecoveryCodes(ctx context.Context, adminID uuid.UUID, codeHashes []string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		return replaceRecoveryCodes(tx, adminID, codeHashes)
	})
}

func replaceRecoveryCodes(tx *gorm.DB, adminID uuid.UUID, codeHashes []string) error {
	if err := tx.Where("admin_id = ?", adminID).Delete(&entities.AdminRecoveryCode{}).Error; err != nil {
		return err
	}
	if len(codeHashes) == 0 {
		return nil
	}
	rows := make([]entities.AdminRecoveryCode, len(codeHashes))
	for i, h := range codeHashes {
		rows[i] = entities.AdminRecoveryCode{ID: uuid.New(), AdminID: adminID, CodeHash: h}
	}
	return tx.Create(&rows).Error
}

func (r *adminRepository) CountUnusedRecoveryCodes(ctx context.Context, adminID uuid.UUID) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.AdminRecoveryCode{}).
		Where("admin_id = ? AND used_at IS NULL", adminID).Count(&n).Error
	return n, err
}

func (r *adminRepository) ResetTOTP(ctx context.Context, adminID uuid.UUID) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&entities.Admin{}).Where("id = ?", adminID).
			Updates(map[string]any{"totp_secret": nil, "totp_enabled_at": nil, "totp_last_step": nil}).Error; err != nil {
			return err
		}
		return replaceRecoveryCodes(tx, adminID, nil)
	})
}

// ---------------------------------------------------------------------------

type roleRepository struct {
	db *gorm.DB
}

func NewRoleRepository(db *gorm.DB) repository.RoleRepository {
	return &roleRepository{db: db}
}

func (r *roleRepository) List(ctx context.Context) ([]entities.Role, error) {
	var roles []entities.Role
	err := r.db.WithContext(ctx).Preload("Permissions").Order("is_super DESC, name ASC").Find(&roles).Error
	return roles, err
}

func (r *roleRepository) GetByID(ctx context.Context, id uuid.UUID) (*entities.Role, error) {
	var role entities.Role
	if err := r.db.WithContext(ctx).Preload("Permissions").First(&role, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &role, nil
}

func (r *roleRepository) GetByName(ctx context.Context, name string) (*entities.Role, error) {
	var role entities.Role
	if err := r.db.WithContext(ctx).Preload("Permissions").First(&role, "lower(name) = ?", strings.ToLower(strings.TrimSpace(name))).Error; err != nil {
		return nil, err
	}
	return &role, nil
}

func (r *roleRepository) Save(ctx context.Context, role *entities.Role, permissions []string) error {
	return r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Omit("Permissions", "CreatedAt").Save(role).Error; err != nil {
			return err
		}
		if err := tx.Where("role_id = ?", role.ID).Delete(&entities.RolePermission{}).Error; err != nil {
			return err
		}
		if role.IsSuper || len(permissions) == 0 {
			// A super role holds everything; storing a list would only go stale.
			return nil
		}
		rows := make([]entities.RolePermission, 0, len(permissions))
		for _, p := range permissions {
			rows = append(rows, entities.RolePermission{RoleID: role.ID, Permission: p})
		}
		return tx.Create(&rows).Error
	})
}

func (r *roleRepository) Delete(ctx context.Context, id uuid.UUID) error {
	return r.db.WithContext(ctx).Delete(&entities.Role{}, "id = ?", id).Error
}

func (r *roleRepository) CountAdmins(ctx context.Context, roleID uuid.UUID) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.Admin{}).Where("role_id = ?", roleID).Count(&n).Error
	return n, err
}

// ---------------------------------------------------------------------------

type auditRepository struct {
	db *gorm.DB
}

func NewAuditRepository(db *gorm.DB) repository.AuditRepository {
	return &auditRepository{db: db}
}

func (r *auditRepository) Create(ctx context.Context, entry *entities.AdminAuditLog) error {
	if entry.ID == uuid.Nil {
		entry.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Omit("Admin").Create(entry).Error
}

func (r *auditRepository) List(ctx context.Context, f repository.AuditFilter) ([]entities.AdminAuditLog, int64, error) {
	page := f.Page.Normalize()
	q := r.db.WithContext(ctx).Model(&entities.AdminAuditLog{})
	if f.AdminID != nil {
		q = q.Where("admin_id = ?", *f.AdminID)
	}
	if f.Action != "" {
		q = q.Where("action = ?", f.Action)
	}
	if f.TargetType != "" {
		q = q.Where("target_type = ?", f.TargetType)
	}
	if f.TargetID != "" {
		q = q.Where("target_id = ?", f.TargetID)
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	var entries []entities.AdminAuditLog
	err := q.Preload("Admin").Order("created_at DESC").Offset(page.Offset()).Limit(page.Size).Find(&entries).Error
	return entries, total, err
}
