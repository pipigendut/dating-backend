package adminsvc

import (
	"context"
	"errors"
	"fmt"
	"net/mail"
	"slices"
	"strings"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/pkg/auth"
	"gorm.io/gorm"
)

const minPasswordLength = 12

// AccountService manages admin accounts and roles.
//
// Besides the permission check on the endpoint, two rules prevent privilege
// escalation: only a super admin may create, edit or assign a super role, and a
// non-super admin may only grant permissions they hold themselves. The last
// active super admin can never be removed.
type AccountService struct {
	admins  repository.AdminRepository
	roles   repository.RoleRepository
	auth    *AuthService
	auditor *Auditor
}

func NewAccountService(admins repository.AdminRepository, roles repository.RoleRepository, authSvc *AuthService, auditor *Auditor) *AccountService {
	return &AccountService{admins: admins, roles: roles, auth: authSvc, auditor: auditor}
}

// ---- admins ----------------------------------------------------------------

type CreateAdminInput struct {
	Email    string
	Name     string
	Password string
	RoleID   uuid.UUID
}

type UpdateAdminInput struct {
	Name     *string
	RoleID   *uuid.UUID
	IsActive *bool
}

func (s *AccountService) ListAdmins(ctx context.Context, search string, page repository.Page) ([]entities.Admin, int64, error) {
	return s.admins.List(ctx, search, page)
}

func (s *AccountService) GetAdmin(ctx context.Context, id uuid.UUID) (*entities.Admin, error) {
	admin, err := s.admins.GetByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: admin", ErrNotFound)
	}
	return admin, err
}

func (s *AccountService) CreateAdmin(ctx context.Context, actor Actor, in CreateAdminInput) (*entities.Admin, error) {
	email, err := normalizeEmail(in.Email)
	if err != nil {
		return nil, err
	}
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrValidation)
	}
	if err := validatePassword(in.Password); err != nil {
		return nil, err
	}
	role, err := s.assignableRole(ctx, actor, in.RoleID)
	if err != nil {
		return nil, err
	}
	if _, err := s.admins.GetByEmail(ctx, email); err == nil {
		return nil, fmt.Errorf("%w: an admin with this email already exists", ErrConflict)
	}

	hash, err := auth.HashPassword(in.Password)
	if err != nil {
		return nil, err
	}
	admin := &entities.Admin{Email: email, Name: name, PasswordHash: hash, RoleID: role.ID, IsActive: true}
	admin.ID = uuid.New()
	if err := s.admins.Create(ctx, admin); err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionAdminCreate, "admin", admin.ID.String(), map[string]any{"email": email, "role": role.Name})
	return s.GetAdmin(ctx, admin.ID)
}

func (s *AccountService) UpdateAdmin(ctx context.Context, actor Actor, id uuid.UUID, in UpdateAdminInput) (*entities.Admin, error) {
	admin, err := s.GetAdmin(ctx, id)
	if err != nil {
		return nil, err
	}
	changes := map[string]any{}
	wasSuperAndActive := admin.IsActive && admin.Role != nil && admin.Role.IsSuper

	// Editing a super admin is a super admin's business.
	if admin.Role != nil && admin.Role.IsSuper && !actor.isSuper() {
		return nil, fmt.Errorf("%w: only a super admin can change a super admin", ErrForbidden)
	}

	if in.Name != nil {
		name := strings.TrimSpace(*in.Name)
		if name == "" {
			return nil, fmt.Errorf("%w: name cannot be empty", ErrValidation)
		}
		admin.Name = name
		changes["name"] = name
	}
	if in.RoleID != nil && *in.RoleID != admin.RoleID {
		role, err := s.assignableRole(ctx, actor, *in.RoleID)
		if err != nil {
			return nil, err
		}
		admin.RoleID = role.ID
		admin.Role = role
		changes["role"] = role.Name
	}
	if in.IsActive != nil && *in.IsActive != admin.IsActive {
		if !*in.IsActive && actor.adminID() != nil && *actor.adminID() == admin.ID {
			return nil, fmt.Errorf("%w: you cannot deactivate your own account", ErrForbidden)
		}
		admin.IsActive = *in.IsActive
		changes["is_active"] = admin.IsActive
	}

	stillSuperAndActive := admin.IsActive && admin.Role != nil && admin.Role.IsSuper
	if wasSuperAndActive && !stillSuperAndActive {
		if err := s.ensureAnotherSuper(ctx); err != nil {
			return nil, err
		}
	}

	if err := s.admins.Update(ctx, admin); err != nil {
		return nil, err
	}
	if !admin.IsActive {
		// Signed out everywhere; Authenticate already rejects inactive admins.
		_ = s.auth.RevokeAll(ctx, admin.ID)
	}
	if len(changes) > 0 {
		s.auditor.Record(ctx, actor, ActionAdminUpdate, "admin", admin.ID.String(), changes)
	}
	return s.GetAdmin(ctx, admin.ID)
}

// ResetPassword sets a new password and signs the admin out everywhere.
func (s *AccountService) ResetPassword(ctx context.Context, actor Actor, id uuid.UUID, password string) error {
	admin, err := s.GetAdmin(ctx, id)
	if err != nil {
		return err
	}
	isSelf := actor.adminID() != nil && *actor.adminID() == admin.ID
	if admin.Role != nil && admin.Role.IsSuper && !actor.isSuper() && !isSelf {
		return fmt.Errorf("%w: only a super admin can reset a super admin's password", ErrForbidden)
	}
	if err := validatePassword(password); err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	admin.PasswordHash = hash
	admin.FailedLoginCount = 0
	admin.LockedUntil = nil
	if err := s.admins.Update(ctx, admin); err != nil {
		return err
	}
	_ = s.auth.RevokeAll(ctx, admin.ID)
	s.auditor.Record(ctx, actor, ActionAdminResetPassword, "admin", admin.ID.String(), nil)
	return nil
}

// ResetTwoFactor turns off another admin's 2FA, for when they lost both
// their authenticator and their recovery codes. Only a super admin may do it.
// The admin is signed out everywhere and sets 2FA up again on their next
// sign-in.
func (s *AccountService) ResetTwoFactor(ctx context.Context, actor Actor, id uuid.UUID) error {
	if !actor.isSuper() {
		return fmt.Errorf("%w: only a super admin can reset two-factor authentication", ErrForbidden)
	}
	if actor.Principal.Admin.ID == id {
		return fmt.Errorf("%w: you cannot reset your own two-factor authentication; use your recovery codes", ErrForbidden)
	}
	admin, err := s.GetAdmin(ctx, id)
	if err != nil {
		return err
	}
	if err := s.admins.ResetTOTP(ctx, admin.ID); err != nil {
		return err
	}
	_ = s.auth.RevokeAll(ctx, admin.ID)
	s.auditor.Record(ctx, actor, ActionTwoFactorReset, "admin", admin.ID.String(), map[string]any{"email": admin.Email})
	return nil
}

// ChangeOwnPassword lets an admin change their password, given the current one.
func (s *AccountService) ChangeOwnPassword(ctx context.Context, actor Actor, current, next string) error {
	id := actor.adminID()
	if id == nil {
		return ErrUnauthenticated
	}
	admin, err := s.GetAdmin(ctx, *id)
	if err != nil {
		return err
	}
	if !auth.CheckPasswordHash(current, admin.PasswordHash) {
		return fmt.Errorf("%w: the current password is incorrect", ErrValidation)
	}
	return s.ResetPassword(ctx, actor, admin.ID, next)
}

// ---- roles -----------------------------------------------------------------

type SaveRoleInput struct {
	Name        string
	Description string
	IsSuper     bool
	Permissions []rbac.Permission
}

// RoleWithUsage is a role and how many admins hold it.
type RoleWithUsage struct {
	entities.Role
	AdminCount int64 `json:"admin_count"`
}

func (s *AccountService) ListRoles(ctx context.Context) ([]RoleWithUsage, error) {
	roles, err := s.roles.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]RoleWithUsage, 0, len(roles))
	for _, r := range roles {
		n, err := s.roles.CountAdmins(ctx, r.ID)
		if err != nil {
			return nil, err
		}
		out = append(out, RoleWithUsage{Role: r, AdminCount: n})
	}
	return out, nil
}

func (s *AccountService) GetRole(ctx context.Context, id uuid.UUID) (*entities.Role, error) {
	role, err := s.roles.GetByID(ctx, id)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: role", ErrNotFound)
	}
	return role, err
}

func (s *AccountService) CreateRole(ctx context.Context, actor Actor, in SaveRoleInput) (*entities.Role, error) {
	role := &entities.Role{}
	role.ID = uuid.New()
	return s.saveRole(ctx, actor, role, in, true)
}

func (s *AccountService) UpdateRole(ctx context.Context, actor Actor, id uuid.UUID, in SaveRoleInput) (*entities.Role, error) {
	role, err := s.GetRole(ctx, id)
	if err != nil {
		return nil, err
	}
	if role.IsSuper && !actor.isSuper() {
		return nil, fmt.Errorf("%w: only a super admin can change a super role", ErrForbidden)
	}
	if role.IsSuper && !in.IsSuper {
		// Taking super away from a role must not leave nobody in charge.
		holders, err := s.roles.CountAdmins(ctx, role.ID)
		if err != nil {
			return nil, err
		}
		if holders > 0 {
			if err := s.ensureAnotherSuperOutside(ctx, role.ID); err != nil {
				return nil, err
			}
		}
	}
	return s.saveRole(ctx, actor, role, in, false)
}

func (s *AccountService) DeleteRole(ctx context.Context, actor Actor, id uuid.UUID) error {
	role, err := s.GetRole(ctx, id)
	if err != nil {
		return err
	}
	if role.IsSuper && !actor.isSuper() {
		return fmt.Errorf("%w: only a super admin can delete a super role", ErrForbidden)
	}
	n, err := s.roles.CountAdmins(ctx, id)
	if err != nil {
		return err
	}
	if n > 0 {
		return fmt.Errorf("%w: %d admin(s) still have this role", ErrConflict, n)
	}
	if err := s.roles.Delete(ctx, id); err != nil {
		return err
	}
	s.auditor.Record(ctx, actor, ActionRoleDelete, "role", id.String(), map[string]any{"name": role.Name})
	return nil
}

func (s *AccountService) saveRole(ctx context.Context, actor Actor, role *entities.Role, in SaveRoleInput, isNew bool) (*entities.Role, error) {
	name := strings.TrimSpace(in.Name)
	if name == "" {
		return nil, fmt.Errorf("%w: name is required", ErrValidation)
	}
	if in.IsSuper && !actor.isSuper() {
		return nil, fmt.Errorf("%w: only a super admin can create a super role", ErrForbidden)
	}
	if existing, err := s.roles.GetByName(ctx, name); err == nil && existing.ID != role.ID {
		return nil, fmt.Errorf("%w: a role named %q already exists", ErrConflict, name)
	}

	perms := make([]string, 0, len(in.Permissions))
	for _, p := range in.Permissions {
		if !rbac.IsKnown(p) {
			return nil, fmt.Errorf("%w: unknown permission %q", ErrValidation, p)
		}
		if !actor.Principal.Can(p) {
			return nil, fmt.Errorf("%w: you cannot grant %q, which you do not have", ErrForbidden, p)
		}
		if !slices.Contains(perms, string(p)) {
			perms = append(perms, string(p))
		}
	}

	role.Name = name
	role.Description = strings.TrimSpace(in.Description)
	role.IsSuper = in.IsSuper
	if err := s.roles.Save(ctx, role, perms); err != nil {
		return nil, err
	}
	s.auditor.Record(ctx, actor, ActionRoleSave, "role", role.ID.String(), map[string]any{
		"name": role.Name, "is_super": role.IsSuper, "permissions": perms, "created": isNew,
	})
	return s.GetRole(ctx, role.ID)
}

// assignableRole loads a role the actor may give to an admin.
func (s *AccountService) assignableRole(ctx context.Context, actor Actor, roleID uuid.UUID) (*entities.Role, error) {
	role, err := s.roles.GetByID(ctx, roleID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, fmt.Errorf("%w: role does not exist", ErrValidation)
	}
	if err != nil {
		return nil, err
	}
	if role.IsSuper && !actor.isSuper() {
		return nil, fmt.Errorf("%w: only a super admin can assign a super role", ErrForbidden)
	}
	for _, rp := range role.Permissions {
		if !actor.Principal.Can(rbac.Permission(rp.Permission)) {
			return nil, fmt.Errorf("%w: role %q grants %q, which you do not have", ErrForbidden, role.Name, rp.Permission)
		}
	}
	return role, nil
}

// ensureAnotherSuper fails when removing one active super admin would leave none.
func (s *AccountService) ensureAnotherSuper(ctx context.Context) error {
	n, err := s.admins.CountActiveSuper(ctx)
	if err != nil {
		return err
	}
	if n <= 1 {
		return fmt.Errorf("%w: this is the last active super admin", ErrConflict)
	}
	return nil
}

// ensureAnotherSuperOutside fails when no active super admin would remain once
// roleID stops being super.
func (s *AccountService) ensureAnotherSuperOutside(ctx context.Context, roleID uuid.UUID) error {
	total, err := s.admins.CountActiveSuper(ctx)
	if err != nil {
		return err
	}
	inRole, err := s.roles.CountAdmins(ctx, roleID)
	if err != nil {
		return err
	}
	if total-inRole < 1 {
		return fmt.Errorf("%w: no other active super admin would remain", ErrConflict)
	}
	return nil
}

func normalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if addr, err := mail.ParseAddress(email); err != nil || addr.Address != email {
		return "", fmt.Errorf("%w: a valid email is required", ErrValidation)
	}
	return email, nil
}

func validatePassword(p string) error {
	if len(p) < minPasswordLength {
		return fmt.Errorf("%w: the password must be at least %d characters", ErrValidation, minPasswordLength)
	}
	return nil
}
