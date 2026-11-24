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
