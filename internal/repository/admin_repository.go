package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// AdminRepository stores admin accounts and their sessions. Admins are always
// loaded with their role and its permissions.
type AdminRepository interface {
	GetByEmail(ctx context.Context, email string) (*entities.Admin, error)
	GetByID(ctx context.Context, id uuid.UUID) (*entities.Admin, error)
	List(ctx context.Context, search string, page Page) ([]entities.Admin, int64, error)
	Create(ctx context.Context, admin *entities.Admin) error
	// Update saves the account fields (not the role association).
	Update(ctx context.Context, admin *entities.Admin) error
	// CountActiveSuper counts active admins whose role is a super role.
	CountActiveSuper(ctx context.Context) (int64, error)

	CreateSession(ctx context.Context, session *entities.AdminSession) error
	GetSessionByHash(ctx context.Context, tokenHash string) (*entities.AdminSession, error)
	// RevokeSession revokes a session that is still active and reports
	// whether it did; a session can be used for one refresh only.
	RevokeSession(ctx context.Context, id uuid.UUID, at time.Time) (bool, error)

	// Two-factor authentication. Update never touches these columns, so a
	// stale copy of the admin cannot undo them.

	// SetPendingTOTP stores a new (encrypted) secret that is not enabled yet,
	// in place of previous ("" for none). It reports false, storing nothing,
	// when 2FA is on or the stored secret is no longer previous: another
	// request stored one first.
	SetPendingTOTP(ctx context.Context, adminID uuid.UUID, previous, encryptedSecret string) (bool, error)
	// EnableTOTP turns 2FA on and replaces the recovery codes, in one go.
	EnableTOTP(ctx context.Context, adminID uuid.UUID, at time.Time, recoveryCodeHashes []string) error
	// ClaimTOTPStep records that the code of step was used. It reports false
	// if that step or a later one was already used (a replayed code).
	ClaimTOTPStep(ctx context.Context, adminID uuid.UUID, step int64) (bool, error)
	// UseRecoveryCode spends an unused recovery code and reports whether
	// there was one with this hash.
	UseRecoveryCode(ctx context.Context, adminID uuid.UUID, codeHash string, at time.Time) (bool, error)
	ReplaceRecoveryCodes(ctx context.Context, adminID uuid.UUID, codeHashes []string) error
	CountUnusedRecoveryCodes(ctx context.Context, adminID uuid.UUID) (int64, error)
	// ResetTOTP turns 2FA off and deletes the recovery codes; the admin sets
	// it up again on their next sign-in.
	ResetTOTP(ctx context.Context, adminID uuid.UUID) error
	// ListActiveSessions returns the current row of every session of an admin
	// that is neither ended nor expired, most recently used first.
	ListActiveSessions(ctx context.Context, adminID uuid.UUID, now time.Time) ([]entities.AdminSession, error)
	// EndSession ends one session (a token family) of an admin and reports
	// whether it was still open.
	EndSession(ctx context.Context, adminID, familyID uuid.UUID, at time.Time) (bool, error)
	// EndAllSessions ends every session of an admin except keep (uuid.Nil
	// keeps none) and returns how many were open.
	EndAllSessions(ctx context.Context, adminID, keep uuid.UUID, at time.Time) (int64, error)
	// IsSessionEnded reports whether a session was signed out or revoked.
	IsSessionEnded(ctx context.Context, familyID uuid.UUID) (bool, error)
}

// RoleRepository stores roles with their permissions.
type RoleRepository interface {
	List(ctx context.Context) ([]entities.Role, error)
	GetByID(ctx context.Context, id uuid.UUID) (*entities.Role, error)
	GetByName(ctx context.Context, name string) (*entities.Role, error)
	// Save creates or updates a role and replaces its permissions.
	Save(ctx context.Context, role *entities.Role, permissions []string) error
	Delete(ctx context.Context, id uuid.UUID) error
	CountAdmins(ctx context.Context, roleID uuid.UUID) (int64, error)
}

// AuditFilter narrows the audit log.
type AuditFilter struct {
	AdminID    *uuid.UUID
	Action     string
	TargetType string
	TargetID   string
	Page       Page
}

type AuditRepository interface {
	Create(ctx context.Context, entry *entities.AdminAuditLog) error
	List(ctx context.Context, filter AuditFilter) ([]entities.AdminAuditLog, int64, error)
}

// AdminUserFilter narrows the user list of the dashboard.
type AdminUserFilter struct {
	Search   string // name or email
	Status   entities.UserStatus
	Verified *bool
	Premium  *bool
	Page     Page
}

// MediaFilter narrows the media list of the dashboard.
type MediaFilter struct {
	Purpose entities.MediaPurpose
	Kind    entities.MediaKind
	OwnerID *uuid.UUID
	Page    Page
}

// OverviewStats are the headline numbers of the dashboard.
type OverviewStats struct {
	TotalUsers           int64 `json:"total_users"`
	NewUsers             int64 `json:"new_users"`
	ActiveUsers          int64 `json:"active_users"`
	VerifiedUsers        int64 `json:"verified_users"`
	BannedUsers          int64 `json:"banned_users"`
	ActiveSubscriptions  int64 `json:"active_subscriptions"`
	Matches              int64 `json:"matches"`
	NewMatches           int64 `json:"new_matches"`
	Messages             int64 `json:"messages"`
	NewMessages          int64 `json:"new_messages"`
	PendingVerifications int64 `json:"pending_verifications"`
}

// SignupsPerDay is one point of the signups chart.
type SignupsPerDay struct {
	Day   time.Time `json:"day"`
	Count int64     `json:"count"`
}

// BackofficeRepository holds the read-heavy queries of the dashboard.
type BackofficeRepository interface {
	ListUsers(ctx context.Context, filter AdminUserFilter) ([]entities.User, int64, error)
	// GetUser loads a user with everything the detail page shows.
	GetUser(ctx context.Context, id uuid.UUID) (*entities.User, error)
	SetUserBan(ctx context.Context, id uuid.UUID, banned bool, reason string, at time.Time) error
	// GrantSubscription starts or extends the user's subscription to a plan.
	GrantSubscription(ctx context.Context, userID, planID uuid.UUID, until time.Time) error
	// GrantConsumable adds (or, with a negative amount, removes) boosts or crushes.
	GrantConsumable(ctx context.Context, userID uuid.UUID, itemType string, amount int) error
	ListUserSubscriptions(ctx context.Context, activeOnly bool, page Page) ([]entities.UserSubscription, int64, error)

	Overview(ctx context.Context, since time.Time) (OverviewStats, error)
	SignupsPerDay(ctx context.Context, since time.Time) ([]SignupsPerDay, error)

	ListMedia(ctx context.Context, filter MediaFilter) ([]entities.Media, int64, error)
	// DetachMedia removes every reference to a media file (profile photo,
	// message attachment, announcement image) ahead of deleting it.
	DetachMedia(ctx context.Context, mediaID uuid.UUID) error

	// UserBlocks returns who a user blocked, and who blocked them (directly or
	// through a group they are in), newest first.
	UserBlocks(ctx context.Context, userID uuid.UUID) (UserBlocks, error)
}

// UserBlocks is the block activity around one user, for moderation.
type UserBlocks struct {
	Blocked   []BlockedByUser
	BlockedBy []BlockerOfUser
}

// BlockedByUser is a user or group the user blocked.
type BlockedByUser struct {
	EntityID   uuid.UUID
	EntityType string     // user or group
	UserID     *uuid.UUID // set for a user
	Name       string     // the user's name or the group's name
	CreatedAt  time.Time
}

// BlockerOfUser is someone who blocked the user, or a group the user is in.
type BlockerOfUser struct {
	UserID    uuid.UUID
	Name      string
	GroupName string // set when the block was on a group the user is in
	CreatedAt time.Time
}

// CatalogRepository manages what is for sale: subscription plans (what a
// subscriber gets) and products (how plans, boosts and crushes are sold).
type CatalogRepository interface {
	ListPlans(ctx context.Context) ([]entities.SubscriptionPlan, error)
	GetPlan(ctx context.Context, id uuid.UUID) (*entities.SubscriptionPlan, error)
	// SavePlan creates or updates a plan and replaces its features.
	SavePlan(ctx context.Context, plan *entities.SubscriptionPlan) error
	// ListProducts lists every product, active or not, with its plan.
	ListProducts(ctx context.Context) ([]entities.Product, error)
	GetProduct(ctx context.Context, id uuid.UUID) (*entities.Product, error)
	SaveProduct(ctx context.Context, product *entities.Product) error
	// DeleteProduct deletes a product nobody bought; ProductHasOrders tells.
	DeleteProduct(ctx context.Context, id uuid.UUID) error
	ProductHasOrders(ctx context.Context, id uuid.UUID) (bool, error)
}
