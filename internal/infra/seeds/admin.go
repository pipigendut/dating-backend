package seeds

import (
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/pkg/auth"
	"gorm.io/gorm"
)

var logger = logging.Component("seed")

// defaultRole is a role created on first seeding. Existing roles are left as
// they are, so changes made from the dashboard survive re-seeding.
type defaultRole struct {
	name        string
	description string
	isSuper     bool
	permissions []rbac.Permission
}

var defaultRoles = []defaultRole{
	{
		name:        "Super Admin",
		description: "Full access, including admin accounts and roles",
		isSuper:     true,
	},
	{
		name:        "Admin",
		description: "Runs the app day to day; cannot manage admin accounts or roles",
		permissions: []rbac.Permission{
			rbac.DashboardView,
			rbac.UsersView, rbac.UsersManage, rbac.UsersGrant,
			rbac.VerificationsView, rbac.VerificationsReview,
			rbac.ReportsView, rbac.ReportsManage,
			rbac.MediaView, rbac.MediaDelete,
			rbac.ConfigsView,
			rbac.SubscriptionsView, rbac.SubscriptionsManage,
			rbac.PaymentsView, rbac.PaymentsManage,
			rbac.PromotionsView, rbac.PromotionsManage,
			rbac.AnnouncementsView, rbac.AnnouncementsManage,
			rbac.EventsView, rbac.EventsManage,
			rbac.AdminsView, rbac.RolesView,
			rbac.AuditView,
		},
	},
	{
		name:        "Moderator",
		description: "Reviews verifications and content, bans users",
		permissions: []rbac.Permission{
			rbac.DashboardView,
			rbac.UsersView, rbac.UsersManage,
			rbac.VerificationsView, rbac.VerificationsReview,
			rbac.ReportsView, rbac.ReportsManage,
			rbac.MediaView, rbac.MediaDelete,
		},
	},
}

// SeedAdmins creates the default roles and the first super admin.
//
// The super admin comes from SUPERADMIN_EMAIL, SUPERADMIN_PASSWORD and
// SUPERADMIN_NAME. It is created only when no admin with that email exists, so
// re-seeding never resets a password. Without SUPERADMIN_PASSWORD a random one
// is generated and printed once.
func SeedAdmins(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var superRole entities.Role
		for _, dr := range defaultRoles {
			role, err := ensureRole(tx, dr)
			if err != nil {
				return err
			}
			if dr.isSuper {
				superRole = *role
			}
		}
		return ensureSuperAdmin(tx, superRole)
	})
}

func ensureRole(tx *gorm.DB, dr defaultRole) (*entities.Role, error) {
	var role entities.Role
	err := tx.Where("lower(name) = ?", strings.ToLower(dr.name)).First(&role).Error
	if err == nil {
		return &role, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}

	role = entities.Role{Name: dr.name, Description: dr.description, IsSuper: dr.isSuper}
	role.ID = uuid.New()
	if err := tx.Omit("Permissions").Create(&role).Error; err != nil {
		return nil, err
	}
	for _, p := range dr.permissions {
		if err := tx.Create(&entities.RolePermission{RoleID: role.ID, Permission: string(p)}).Error; err != nil {
			return nil, err
		}
	}
	logger.Info("role created", "role", role.Name)
	return &role, nil
}

func ensureSuperAdmin(tx *gorm.DB, superRole entities.Role) error {
	email := strings.ToLower(strings.TrimSpace(os.Getenv("SUPERADMIN_EMAIL")))
	if email == "" {
		email = "superadmin@swipee.local"
	}

	var existing int64
	if err := tx.Model(&entities.Admin{}).Where("lower(email) = ?", email).Count(&existing).Error; err != nil {
		return err
	}
	if existing > 0 {
		return nil
	}

	password := os.Getenv("SUPERADMIN_PASSWORD")
	generated := password == ""
	if generated {
		buf := make([]byte, 18)
		if _, err := rand.Read(buf); err != nil {
			return err
		}
		password = base64.RawURLEncoding.EncodeToString(buf)
	} else if len(password) < 12 {
		return fmt.Errorf("SUPERADMIN_PASSWORD must be at least 12 characters")
	}

	name := strings.TrimSpace(os.Getenv("SUPERADMIN_NAME"))
	if name == "" {
		name = "Super Admin"
	}

	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	admin := entities.Admin{Email: email, Name: name, PasswordHash: hash, RoleID: superRole.ID, IsActive: true}
	admin.ID = uuid.New()
	if err := tx.Omit("Role").Create(&admin).Error; err != nil {
		return err
	}

	if generated {
		// Printed once, on purpose: there is no other way to learn it.
		fmt.Printf("\nCreated super admin %s with password: %s\nChange it after signing in.\n\n", email, password)
	} else {
		logger.Info("super admin created", "email", logging.MaskEmail(email))
	}
	return nil
}
