package dtov1

import (
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

type MasterItemResponse struct {
	ID   uuid.UUID `json:"id"`
	Name string    `json:"name"`
	Icon string    `json:"icon"`
}

type UserSubscriptionResponse struct {
	PlanID    uuid.UUID `json:"plan_id"`
	PlanName  string    `json:"plan_name,omitempty"`
	StartedAt time.Time `json:"started_at"`
	ExpiredAt time.Time `json:"expired_at"`
	IsActive  bool      `json:"is_active"`
}

type ConsumableItemResponse struct {
	ItemType string `json:"item_type"`
	Amount   int    `json:"amount"`
}

type PhotoResponse struct {
	ID     uuid.UUID `json:"id"`
	URL    string    `json:"url"`
	IsMain bool      `json:"is_main"`
}

// OwnProfileResponse is the signed-in user's own profile, with what only they
// may see: email, date of birth, coordinates, plan and balances.
type OwnProfileResponse struct {
	ID       uuid.UUID `json:"id"`
	EntityID uuid.UUID `json:"entity_id"`
	Email    *string   `json:"email,omitempty"`
	// Username is shown to its owner only (organizers invite by it).
	Username string `json:"username"`
	// UsernameNextChangeAt is when the username can be changed again; absent
	// when it can be changed now.
	UsernameNextChangeAt *time.Time                `json:"username_next_change_at,omitempty"`
	Status               entities.UserStatus       `json:"status"`
	FullName             string                    `json:"full_name"`
	DateOfBirth          time.Time                 `json:"date_of_birth"`
	Bio                  string                    `json:"bio"`
	HeightCM             int                       `json:"height_cm"`
	Gender               *MasterItemResponse       `json:"gender,omitempty"`
	RelationshipType     *MasterItemResponse       `json:"relationship_type,omitempty"`
	InterestedGenders    []MasterItemResponse      `json:"interested_genders"`
	Interests            []MasterItemResponse      `json:"interests"`
	Languages            []MasterItemResponse      `json:"languages"`
	Photos               []PhotoResponse           `json:"photos"`
	LocationCity         string                    `json:"location_city,omitempty"`
	LocationCountry      string                    `json:"location_country,omitempty"`
	Latitude             *float64                  `json:"latitude,omitempty"`
	Longitude            *float64                  `json:"longitude,omitempty"`
	Age                  int                       `json:"age"`
	MainPhoto            string                    `json:"main_photo,omitempty"`
	VerifiedAt           *time.Time                `json:"verified_at,omitempty"`
	CreatedAt            time.Time                 `json:"created_at"`
	UpdatedAt            time.Time                 `json:"updated_at"`
	Subscription         *UserSubscriptionResponse `json:"subscription,omitempty"`
	Consumables          []ConsumableItemResponse  `json:"consumables"`
	// ShowInSwipe: false while the user is hidden from Swipe (events only).
	ShowInSwipe bool `json:"show_in_swipe"`
}

// PublicProfileResponse is another user as the app shows them. It has no
// field for anything private (email, date of birth, coordinates, plan): the
// distance is worked out on the server and rounded to whole km.
type PublicProfileResponse struct {
	ID               uuid.UUID           `json:"id"`
	EntityID         uuid.UUID           `json:"entity_id"`
	FullName         string              `json:"full_name"`
	Age              int                 `json:"age"`
	Bio              string              `json:"bio"`
	HeightCM         int                 `json:"height_cm"`
	Gender           *MasterItemResponse `json:"gender,omitempty"`
	RelationshipType *MasterItemResponse `json:"relationship_type,omitempty"`
	// Lists are always sent, empty when there is nothing (or, in the short
	// form lists of people use, when they are not loaded).
	Interests       []MasterItemResponse `json:"interests"`
	Languages       []MasterItemResponse `json:"languages"`
	Photos          []PhotoResponse      `json:"photos"`
	MainPhoto       string               `json:"main_photo,omitempty"`
	LocationCity    string               `json:"location_city,omitempty"`
	LocationCountry string               `json:"location_country,omitempty"`
	IsVerified      bool                 `json:"is_verified"`
	// DistanceKm is how far they are from the viewer's saved location, in
	// whole km; null when either location is unknown.
	DistanceKm *int `json:"distance_km"`
}

type EntityResponse struct {
	ID    uuid.UUID              `json:"id"`
	Type  string                 `json:"type"`
	User  *PublicProfileResponse `json:"user,omitempty"`
	Group *GroupResponse         `json:"group,omitempty"`
}

type GroupResponse struct {
	ID         uuid.UUID               `json:"id"`
	EntityID   uuid.UUID               `json:"entity_id"`
	Name       string                  `json:"name"`
	CreatedBy  uuid.UUID               `json:"created_by"`
	Members    []PublicProfileResponse `json:"members"`
	MainPhotos []string                `json:"main_photos"`
}

// SubmitVerificationRequest references a selfie uploaded with purpose "verification_selfie".
type SubmitVerificationRequest struct {
	MediaID uuid.UUID `json:"media_id" binding:"required"`
}

// VerificationResponse is a face verification request as the user sees it.
type VerificationResponse struct {
	ID string `json:"id"`
	// Status is pending, approved or rejected.
	Status string `json:"status"`
	// Mode is how this request was decided: auto or manual.
	Mode        string     `json:"mode"`
	ReviewNote  string     `json:"review_note,omitempty"`
	SubmittedAt time.Time  `json:"submitted_at"`
	ReviewedAt  *time.Time `json:"reviewed_at,omitempty"`
}

// VerificationStatusResponse is the user's latest request and the current mode.
type VerificationStatusResponse struct {
	// Mode is how new requests are decided right now: auto or manual.
	Mode    string                `json:"mode"`
	Request *VerificationResponse `json:"request"`
}
