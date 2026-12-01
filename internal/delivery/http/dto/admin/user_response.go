package admindto

import (
	"time"

	"github.com/google/uuid"
)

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
	// Source: paid, promo or admin; OrderID the order it comes from, when
	// paid.
	Source  string     `json:"source"`
	OrderID *uuid.UUID `json:"order_id,omitempty"`
	// Store bills it (ios, android), absent for a web pass, a promo or an
	// admin grant; Renews whether that store renews it.
	Store  string `json:"store,omitempty"`
	Renews bool   `json:"renews"`
	// CarriedDays run on after the store's billing period (what was left of
	// the plan it replaced, days bought on the web); PeriodEndsAt is when
	// that period ends. ExpiredAt includes them.
	CarriedDays  int        `json:"carried_days"`
	PeriodEndsAt *time.Time `json:"period_ends_at,omitempty"`
	// RemindedFor is the end the user was last reminded of.
	RemindedFor *time.Time `json:"reminded_for,omitempty"`
}

type UserDetail struct {
	UserListItem
	Bio             string                `json:"bio"`
	DateOfBirth     time.Time             `json:"date_of_birth"`
	HeightCM        int                   `json:"height_cm"`
	Gender          string                `json:"gender,omitempty"`
	LocationCountry string                `json:"location_country,omitempty"`
	BanReason       string                `json:"ban_reason,omitempty"`
	Photos          []PhotoResponse       `json:"photos"`
	Subscription    *SubscriptionResponse `json:"subscription,omitempty"`
	Consumables     map[string]int        `json:"consumables"`
	Interests       []string              `json:"interests"`
	DeviceCount     int                   `json:"device_count"`
}
