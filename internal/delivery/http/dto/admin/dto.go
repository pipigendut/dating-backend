// Package admindto holds the request and response bodies of the admin API.
package admindto

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// Paginated wraps a page of a list.
type Paginated[T any] struct {
	Items    []T   `json:"items"`
	Page     int   `json:"page"`
	PageSize int   `json:"page_size"`
	Total    int64 `json:"total"`
}

// ---- auth ------------------------------------------------------------------

type LoginRequest struct {
	Email    string `json:"email" binding:"required" example:"admin@swipee.app"`
	Password string `json:"password" binding:"required"`
}

type RefreshRequest struct {
	RefreshToken string `json:"refresh_token" binding:"required"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required"`
}

type TokenResponse struct {
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

type LoginResponse struct {
	TokenResponse
	Admin MeResponse `json:"admin"`
}

// MeResponse is the signed-in admin and what they may do.
type MeResponse struct {
	AdminResponse
	Permissions []string `json:"permissions"`
	IsSuper     bool     `json:"is_super"`
}

// ---- admins and roles --------------------------------------------------------

type RoleSummary struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	IsSuper bool      `json:"is_super"`
}

type AdminResponse struct {
	ID          uuid.UUID    `json:"id"`
	Email       string       `json:"email"`
	Name        string       `json:"name"`
	IsActive    bool         `json:"is_active"`
	LastLoginAt *time.Time   `json:"last_login_at,omitempty"`
	CreatedAt   time.Time    `json:"created_at"`
	Role        *RoleSummary `json:"role,omitempty"`
}

type CreateAdminRequest struct {
	Email    string    `json:"email" binding:"required"`
	Name     string    `json:"name" binding:"required"`
	Password string    `json:"password" binding:"required"`
	RoleID   uuid.UUID `json:"role_id" binding:"required"`
}

type UpdateAdminRequest struct {
	Name     *string    `json:"name"`
	RoleID   *uuid.UUID `json:"role_id"`
	IsActive *bool      `json:"is_active"`
}

type ResetPasswordRequest struct {
	Password string `json:"password" binding:"required"`
}

type RoleResponse struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsSuper     bool      `json:"is_super"`
	Permissions []string  `json:"permissions"`
	AdminCount  *int64    `json:"admin_count,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}

type SaveRoleRequest struct {
	Name        string   `json:"name" binding:"required"`
	Description string   `json:"description"`
	IsSuper     bool     `json:"is_super"`
	Permissions []string `json:"permissions"`
}

// ---- users -------------------------------------------------------------------

type MediaResponse struct {
	ID         uuid.UUID  `json:"id"`
	OwnerID    *uuid.UUID `json:"owner_id,omitempty"`
	Purpose    string     `json:"purpose"`
	Kind       string     `json:"kind"`
	Visibility string     `json:"visibility"`
	MimeType   string     `json:"mime_type"`
	SizeBytes  int64      `json:"size_bytes"`
	Width      *int       `json:"width,omitempty"`
	Height     *int       `json:"height,omitempty"`
	DurationMs *int       `json:"duration_ms,omitempty"`
	URL        string     `json:"url"`
	CreatedAt  time.Time  `json:"created_at"`
}

type UserListItem struct {
	ID           uuid.UUID  `json:"id"`
	FullName     string     `json:"full_name"`
	Email        string     `json:"email"`
	Status       string     `json:"status"`
	IsPremium    bool       `json:"is_premium"`
	VerifiedAt   *time.Time `json:"verified_at,omitempty"`
	BannedAt     *time.Time `json:"banned_at,omitempty"`
	PhotoURL     string     `json:"photo_url,omitempty"`
	CreatedAt    time.Time  `json:"created_at"`
	LastActive   time.Time  `json:"last_active_at"`
	Age          int        `json:"age"`
	LocationCity string     `json:"location_city,omitempty"`
}

type PhotoResponse struct {
	ID     uuid.UUID     `json:"id"`
	IsMain bool          `json:"is_main"`
	Media  MediaResponse `json:"media"`
}

type SubscriptionResponse struct {
	PlanID    uuid.UUID `json:"plan_id"`
	PlanName  string    `json:"plan_name"`
	StartedAt time.Time `json:"started_at"`
	ExpiredAt time.Time `json:"expired_at"`
	IsActive  bool      `json:"is_active"`
}

type UserDetail struct {
	UserListItem
	Bio             string                `json:"bio"`
	DateOfBirth     time.Time             `json:"date_of_birth"`
	HeightCM        int                   `json:"height_cm"`
	Gender          string                `json:"gender,omitempty"`
	LocationCountry string                `json:"location_country,omitempty"`
	BanReason       string                `json:"ban_reason,omitempty"`
	SwipeCountToday int                   `json:"swipe_count_today"`
	Photos          []PhotoResponse       `json:"photos"`
	Subscription    *SubscriptionResponse `json:"subscription,omitempty"`
	Consumables     map[string]int        `json:"consumables"`
	Interests       []string              `json:"interests"`
	DeviceCount     int                   `json:"device_count"`
}

type BanRequest struct {
	Reason string `json:"reason" binding:"required"`
}

type GrantSubscriptionRequest struct {
	PlanID uuid.UUID `json:"plan_id" binding:"required"`
	Days   int       `json:"days" binding:"required"`
}

type GrantConsumableRequest struct {
	ItemType string `json:"item_type" binding:"required" example:"boost"`
	Amount   int    `json:"amount" binding:"required"`
}

// ---- verifications -------------------------------------------------------------

type VerificationResponse struct {
	ID         uuid.UUID      `json:"id"`
	Mode       string         `json:"mode"`
	Status     string         `json:"status"`
	Score      *float64       `json:"score,omitempty"`
	ReviewNote string         `json:"review_note,omitempty"`
	ReviewedAt *time.Time     `json:"reviewed_at,omitempty"`
	Reviewer   *AdminResponse `json:"reviewer,omitempty"`
	CreatedAt  time.Time      `json:"created_at"`
	User       *UserListItem  `json:"user,omitempty"`
	Selfie     *MediaResponse `json:"selfie,omitempty"`
	// ProfilePhotos are what the reviewer compares the selfie against (detail only).
	ProfilePhotos []PhotoResponse `json:"profile_photos,omitempty"`
}

type RejectVerificationRequest struct {
	Note string `json:"note" binding:"required"`
}

// ---- configs -----------------------------------------------------------------

type UpdateConfigRequest struct {
	Value json.RawMessage `json:"value" binding:"required" swaggertype:"object"`
}

// ---- media uploads -----------------------------------------------------------

type CreateUploadRequest struct {
	Purpose   string `json:"purpose" binding:"required" example:"advertisement"`
	MimeType  string `json:"mime_type" binding:"required" example:"image/png"`
	SizeBytes int64  `json:"size_bytes" binding:"required"`
}

type UploadTicketResponse struct {
	MediaID   uuid.UUID         `json:"media_id"`
	UploadURL string            `json:"upload_url"`
	Method    string            `json:"method"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expires_at"`
}

type CompleteUploadRequest struct {
	Width  *int `json:"width"`
	Height *int `json:"height"`
}

// ---- catalog -------------------------------------------------------------------

type PriceRequest struct {
	DurationType string  `json:"duration_type" binding:"required" example:"monthly"`
	Price        float64 `json:"price"`
	Currency     string  `json:"currency" example:"USD"`
	ExternalSlug string  `json:"external_slug" binding:"required"`
}

type FeatureRequest struct {
	FeatureKey   string `json:"feature_key" binding:"required"`
	DisplayTitle string `json:"display_title"`
	Category     string `json:"category"`
	Icon         string `json:"icon"`
	IsConsumable bool   `json:"is_consumable"`
	Amount       int    `json:"amount"`
	IsActive     bool   `json:"is_active"`
}

type SavePlanRequest struct {
	Name     string           `json:"name" binding:"required"`
	IsActive bool             `json:"is_active"`
	Prices   []PriceRequest   `json:"prices"`
	Features []FeatureRequest `json:"features"`
}

type SavePackageRequest struct {
	Name     string  `json:"name" binding:"required"`
	ItemType string  `json:"item_type" binding:"required"`
	Amount   int     `json:"amount" binding:"required"`
	Price    float64 `json:"price"`
	IsActive bool    `json:"is_active"`
}

type UserSubscriptionItem struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	PlanName  string    `json:"plan_name"`
	StartedAt time.Time `json:"started_at"`
	ExpiredAt time.Time `json:"expired_at"`
	IsActive  bool      `json:"is_active"`
}

// ---- advertisements ------------------------------------------------------------

type AdResponse struct {
	ID        uuid.UUID      `json:"id"`
	Source    string         `json:"source"`
	Placement string         `json:"placement"`
	ImageURL  string         `json:"image_url"`
	Media     *MediaResponse `json:"media,omitempty"`
	Link      string         `json:"link"`
	Sponsor   string         `json:"sponsor"`
	IsActive  bool           `json:"is_active"`
	SortOrder int            `json:"sort_order"`
	CreatedAt time.Time      `json:"created_at"`
}

type SaveAdRequest struct {
	Source    string     `json:"source" binding:"required"`
	Placement string     `json:"placement" binding:"required"`
	ImageURL  string     `json:"image_url"`
	MediaID   *uuid.UUID `json:"media_id"`
	Link      string     `json:"link"`
	Sponsor   string     `json:"sponsor"`
	IsActive  bool       `json:"is_active"`
	SortOrder int        `json:"sort_order"`
}

// ---- audit -------------------------------------------------------------------

type AuditLogResponse struct {
	ID         uuid.UUID      `json:"id"`
	CreatedAt  time.Time      `json:"created_at"`
	Admin      *AdminResponse `json:"admin,omitempty"`
	Action     string         `json:"action"`
	TargetType string         `json:"target_type"`
	TargetID   string         `json:"target_id"`
	Details    map[string]any `json:"details,omitempty"`
	IP         string         `json:"ip"`
}

// MetaResponse lists the fixed choices the dashboard's forms offer.
type MetaResponse struct {
	Permissions     any      `json:"permissions"`
	ConsumableTypes []string `json:"consumable_types"`
	DurationTypes   []string `json:"duration_types"`
	AdSources       []string `json:"ad_sources"`
	AdPlacements    []string `json:"ad_placements"`
	MediaPurposes   []string `json:"media_purposes"`
}
