package adminsvc

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/testdb"
	"github.com/pipigendut/dating-backend/pkg/auth"
	"gorm.io/gorm"
)

// These tests run against PostgreSQL (see internal/testdb) and are skipped
// without TEST_DATABASE_URL.

const testPassword = "correct-horse-battery"

type fixture struct {
	t        *testing.T
	db       *gorm.DB
	auth     *AuthService
	accounts *AccountService

	// secrets are the admins' 2FA secrets, kept to produce codes.
	secrets map[uuid.UUID]string
}

// code returns the admin's current 2FA code. A code works once per 30-second
// step and tests sign in many times in a row, so the record of the last step
// used is cleared first; replay protection has its own test.
func (f *fixture) code(adminID uuid.UUID) string {
	f.t.Helper()
	if err := f.db.Exec("UPDATE admins SET totp_last_step = NULL WHERE id = ?", adminID).Error; err != nil {
		f.t.Fatal(err)
	}
	c, err := auth.TOTPCode(f.secrets[adminID], time.Now())
	if err != nil {
		f.t.Fatal(err)
	}
	return c
}

// login signs in with both factors, setting 2FA up on the first sign-in.
// Errors from the password step come back unchanged.
func (f *fixture) login(ctx context.Context, email, password string, meta ClientMeta) (*Tokens, *Principal, error) {
	f.t.Helper()
	challenge, err := f.auth.Login(ctx, email, password, meta)
	if err != nil {
		return nil, nil, err
	}
	adminID, _, err := auth.ValidateAdminMFAToken(challenge.Token)
	if err != nil {
		f.t.Fatal(err)
	}
	if challenge.SetupRequired {
		enrollment, err := f.auth.SetupTwoFactor(ctx, challenge.Token)
		if err != nil {
			f.t.Fatalf("2FA setup: %v", err)
		}
		f.secrets[adminID] = enrollment.Secret
		tokens, principal, _, err := f.auth.ActivateTwoFactor(ctx, challenge.Token, f.code(adminID), meta)
		return tokens, principal, err
	}
	return f.auth.VerifyTwoFactor(ctx, challenge.Token, f.code(adminID), "", meta)
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	t.Setenv("ADMIN_JWT_SECRET", strings.Repeat("a", 32))
	db := testdb.Open(t)
	admins, roles := impl.NewAdminRepository(db), impl.NewRoleRepository(db)
	auditor := NewAuditor(impl.NewAuditRepository(db))
	authSvc := NewAuthService(admins, auditor)
	f := &fixture{t: t, db: db, auth: authSvc, accounts: NewAccountService(admins, roles, authSvc, auditor), secrets: map[uuid.UUID]string{}}
	return f
}

func (f *fixture) role(super bool, perms ...rbac.Permission) *entities.Role {
	f.t.Helper()
	role := &entities.Role{Name: "role-" + uuid.NewString()[:8], IsSuper: super}
	role.ID = uuid.New()
	if err := f.db.Omit("Permissions").Create(role).Error; err != nil {
		f.t.Fatal(err)
	}
	for _, p := range perms {
		if err := f.db.Create(&entities.RolePermission{RoleID: role.ID, Permission: string(p)}).Error; err != nil {
			f.t.Fatal(err)
		}
	}
	return role
}

func (f *fixture) admin(role *entities.Role) *entities.Admin {
	f.t.Helper()
	hash, _ := auth.HashPassword(testPassword)
	a := &entities.Admin{Email: fmt.Sprintf("a-%s@example.test", uuid.NewString()[:8]), Name: "Admin", PasswordHash: hash, RoleID: role.ID, IsActive: true}
	a.ID = uuid.New()
	if err := f.db.Omit("Role").Create(a).Error; err != nil {
		f.t.Fatal(err)
	}
	return a
}

// actorFor signs the admin in and returns them as an Actor.
func (f *fixture) actorFor(a *entities.Admin) Actor {
	f.t.Helper()
	_, principal, err := f.login(context.Background(), a.Email, testPassword, ClientMeta{IP: "127.0.0.1"})
	if err != nil {
		f.t.Fatalf("login %s: %v", a.Email, err)
	}
	return Actor{Principal: principal, IP: "127.0.0.1"}
}

func TestLoginAndAuthenticate(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false, rbac.UsersView))

	tokens, principal, err := f.login(ctx, strings.ToUpper(a.Email), testPassword, ClientMeta{})
	if err != nil {
		t.Fatalf("login with the email in another case: %v", err)
	}
	if !principal.Can(rbac.UsersView) || principal.Can(rbac.UsersManage) {
		t.Fatal("principal does not carry exactly the role's permissions")
	}

	got, err := f.auth.Authenticate(ctx, tokens.AccessToken)
	if err != nil || got.Admin.ID != a.ID {
		t.Fatalf("authenticate: %v", err)
	}

	if _, _, err := f.login(ctx, a.Email, "wrong-password", ClientMeta{}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("wrong password: err = %v", err)
	}
	if _, _, err := f.login(ctx, "nobody@example.test", testPassword, ClientMeta{}); !errors.Is(err, ErrInvalidCredentials) {
		t.Fatalf("unknown email: err = %v, want the same error as a wrong password", err)
	}
}

func TestLoginLocksAfterRepeatedFailures(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))

	for i := 1; i < maxFailedLogins; i++ {
		if _, _, err := f.login(ctx, a.Email, "wrong", ClientMeta{}); !errors.Is(err, ErrInvalidCredentials) {
			t.Fatalf("attempt %d: err = %v", i, err)
		}
	}
	if _, _, err := f.login(ctx, a.Email, "wrong", ClientMeta{}); !errors.Is(err, ErrAccountLocked) {
		t.Fatalf("attempt %d: err = %v, want the account locked", maxFailedLogins, err)
	}
	// Even the right password is refused while locked.
	if _, _, err := f.login(ctx, a.Email, testPassword, ClientMeta{}); !errors.Is(err, ErrAccountLocked) {
		t.Fatalf("right password while locked: err = %v", err)
	}

	// Once the lock has passed, the right password works again.
	past := time.Now().Add(-time.Minute)
	f.db.Model(&entities.Admin{}).Where("id = ?", a.ID).Update("locked_until", past)
	if _, _, err := f.login(ctx, a.Email, testPassword, ClientMeta{}); err != nil {
		t.Fatalf("after the lock expired: %v", err)
	}
}

func TestRefreshRotatesAndDetectsReuse(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	a := f.admin(f.role(false))

	first, _, err := f.login(ctx, a.Email, testPassword, ClientMeta{})
	if err != nil {
		t.Fatal(err)
	}
	second, err := f.auth.Refresh(ctx, first.RefreshToken, ClientMeta{})
	if err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if second.RefreshToken == first.RefreshToken {
		t.Fatal("the refresh token was not rotated")
	}

	// Replaying the used token is treated as theft: every session ends.
	if _, err := f.auth.Refresh(ctx, first.RefreshToken, ClientMeta{}); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("replay: err = %v", err)
	}
	if _, err := f.auth.Refresh(ctx, second.RefreshToken, ClientMeta{}); !errors.Is(err, ErrInvalidRefreshToken) {
		t.Fatalf("the legitimate session survived a replayed token: err = %v", err)
	}
}

func TestDeactivatedAdminIsLockedOut(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	superActor := f.actorFor(f.admin(f.role(true)))
	target := f.admin(f.role(false, rbac.UsersView))

	tokens, _, err := f.login(ctx, target.Email, testPassword, ClientMeta{})
	if err != nil {
		t.Fatal(err)
	}

	inactive := false
	if _, err := f.accounts.UpdateAdmin(ctx, superActor, target.ID, UpdateAdminInput{IsActive: &inactive}); err != nil {
		t.Fatal(err)
	}

	if _, err := f.auth.Authenticate(ctx, tokens.AccessToken); !errors.Is(err, ErrAccountInactive) {
		t.Fatalf("access token of a deactivated admin: err = %v", err)
	}
	if _, err := f.auth.Refresh(ctx, tokens.RefreshToken, ClientMeta{}); err == nil {
		t.Fatal("a deactivated admin could refresh")
	}
	if _, _, err := f.login(ctx, target.Email, testPassword, ClientMeta{}); !errors.Is(err, ErrAccountInactive) {
		t.Fatalf("login of a deactivated admin: err = %v", err)
	}
}

func TestPrivilegeEscalationIsBlocked(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	superRole := f.role(true)
	// A role manager without user-management rights.
	manager := f.actorFor(f.admin(f.role(false, rbac.AdminsManage, rbac.RolesManage, rbac.UsersView)))

	if _, err := f.accounts.CreateRole(ctx, manager, SaveRoleInput{Name: "sneaky-" + uuid.NewString()[:6], IsSuper: true}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-super creating a super role: err = %v", err)
	}
	if _, err := f.accounts.CreateRole(ctx, manager, SaveRoleInput{Name: "sneaky-" + uuid.NewString()[:6], Permissions: []rbac.Permission{rbac.UsersManage}}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("granting a permission the actor lacks: err = %v", err)
	}
	if _, err := f.accounts.CreateAdmin(ctx, manager, CreateAdminInput{Email: "x-" + uuid.NewString()[:6] + "@example.test", Name: "X", Password: testPassword, RoleID: superRole.ID}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("assigning a super role: err = %v", err)
	}
	powerful := f.role(false, rbac.UsersManage)
	if _, err := f.accounts.CreateAdmin(ctx, manager, CreateAdminInput{Email: "y-" + uuid.NewString()[:6] + "@example.test", Name: "Y", Password: testPassword, RoleID: powerful.ID}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("assigning a role with permissions the actor lacks: err = %v", err)
	}
	if _, err := f.accounts.UpdateRole(ctx, manager, superRole.ID, SaveRoleInput{Name: superRole.Name, IsSuper: false}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("non-super editing a super role: err = %v", err)
	}

	// Within their own permissions it works.
	role, err := f.accounts.CreateRole(ctx, manager, SaveRoleInput{Name: "viewer-" + uuid.NewString()[:6], Permissions: []rbac.Permission{rbac.UsersView}})
	if err != nil {
		t.Fatalf("granting a permission the actor holds: %v", err)
	}
	if _, err := f.accounts.CreateAdmin(ctx, manager, CreateAdminInput{Email: "z-" + uuid.NewString()[:6] + "@example.test", Name: "Z", Password: testPassword, RoleID: role.ID}); err != nil {
		t.Fatalf("assigning that role: %v", err)
	}
}

func TestLastSuperAdminIsProtected(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	// Start from a clean slate of super admins for this test.
	f.db.Exec("UPDATE admins SET is_active = FALSE WHERE role_id IN (SELECT id FROM roles WHERE is_super)")

	superRole := f.role(true)
	only := f.admin(superRole)
	actor := f.actorFor(only)
	other := f.actorFor(f.admin(f.role(true)))
	// Deactivate the second super admin so `only` is the last one.
	inactive := false
	if _, err := f.accounts.UpdateAdmin(ctx, actor, *other.adminID(), UpdateAdminInput{IsActive: &inactive}); err != nil {
		t.Fatal(err)
	}

	if _, err := f.accounts.UpdateAdmin(ctx, actor, only.ID, UpdateAdminInput{IsActive: &inactive}); !errors.Is(err, ErrForbidden) && !errors.Is(err, ErrConflict) {
		t.Fatalf("deactivating the last super admin (self): err = %v", err)
	}
	plain := f.role(false)
	if _, err := f.accounts.UpdateAdmin(ctx, actor, only.ID, UpdateAdminInput{RoleID: &plain.ID}); !errors.Is(err, ErrConflict) {
		t.Fatalf("demoting the last super admin: err = %v", err)
	}
	if _, err := f.accounts.UpdateRole(ctx, actor, superRole.ID, SaveRoleInput{Name: superRole.Name, IsSuper: false}); !errors.Is(err, ErrConflict) {
		t.Fatalf("removing super from the last super role: err = %v", err)
	}
	if err := f.accounts.DeleteRole(ctx, actor, superRole.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("deleting a role still held: err = %v", err)
	}
}

func TestActionsAreAudited(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	actor := f.actorFor(f.admin(f.role(true)))

	role, err := f.accounts.CreateRole(ctx, actor, SaveRoleInput{Name: "audited-" + uuid.NewString()[:6], Permissions: []rbac.Permission{rbac.UsersView}})
	if err != nil {
		t.Fatal(err)
	}
	var n int64
	f.db.Model(&entities.AdminAuditLog{}).Where("action = ? AND target_id = ? AND admin_id = ?", ActionRoleSave, role.ID.String(), *actor.adminID()).Count(&n)
	if n != 1 {
		t.Fatalf("audit entries for the role = %d, want 1", n)
	}
}

func TestOverviewQueries(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	backoffice := impl.NewBackofficeRepository(f.db)

	since := time.Now().AddDate(0, 0, -7)
	if _, err := backoffice.Overview(ctx, since); err != nil {
		t.Fatalf("overview: %v", err)
	}
	days, err := backoffice.SignupsPerDay(ctx, since)
	if err != nil {
		t.Fatalf("signups per day: %v", err)
	}
	// One point per day, today included, even on days without sign-ups.
	if len(days) != 8 {
		t.Fatalf("signups per day returned %d points, want 8", len(days))
	}
}
