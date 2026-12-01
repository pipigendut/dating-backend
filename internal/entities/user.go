package entities

import (
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/username"
	"gorm.io/gorm"
)

type UserStatus string

const (
	UserStatusOnboarding UserStatus = "onboarding"
	UserStatusActive     UserStatus = "active"
	UserStatusBanned     UserStatus = "banned"
)

type User struct {
	SoftDeleteModel
	EntityID           uuid.UUID `gorm:"type:uuid;not null;index" json:"entity_id"`
	Email              *string   `gorm:"uniqueIndex"`
	PasswordHash       *string
	FullName           string
	DateOfBirth        time.Time `gorm:"index"`
	HeightCM           int       `gorm:"index"`
	Bio                string
	LocationCity       string
	LocationCountry    string
	Latitude           *float64   `gorm:"index"`
	Longitude          *float64   `gorm:"index"`
	GenderID           *uuid.UUID `gorm:"type:uuid;index"`
	RelationshipTypeID *uuid.UUID `gorm:"type:uuid;index"`
	LastActiveAt       time.Time  `gorm:"index"`
	// ShowActive: the people this user chats with see when they are online or
	// were last active; when off, this user does not see theirs either.
	ShowActive bool `gorm:"not null;default:true"`
	// HiddenFromSwipe: the user turned Show me in Swipe off (here for events
	// only): they are in nobody's Swipe deck and don't swipe. Their events,
	// matches and chats are untouched.
	HiddenFromSwipe bool       `gorm:"not null;default:false"`
	Status          UserStatus `gorm:"index"`
	VerifiedAt      *time.Time `gorm:"index"`
	BannedAt        *time.Time
	BanReason       string
	// Username is the handle an organizer invites this user by (see package
	// username), unique among accounts that are not deleted. Lowercase.
	Username string `gorm:"not null"`
	// UsernameChangedAt is when the user last chose their username; nil while
	// it is still the one made for them.
	UsernameChangedAt *time.Time

	// Associations
	Entity           *Entity                 `gorm:"foreignKey:EntityID" json:"entity,omitempty"`
	Gender           *MasterGender           `gorm:"foreignKey:GenderID"`
	RelationshipType *MasterRelationshipType `gorm:"foreignKey:RelationshipTypeID"`
	Photos           []Photo                 `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
	AuthProviders    []AuthProvider          `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
	Devices          []Device                `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
	RefreshTokens    []RefreshToken          `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
	Subscriptions    []UserSubscription      `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`
	Consumables      []UserConsumable        `gorm:"foreignKey:UserID;references:ID;constraint:OnDelete:CASCADE"`

	// Many-to-Many Associations via pivot tables
	InterestedGenders []MasterGender   `gorm:"many2many:user_interested_genders;joinForeignKey:user_id;joinReferences:gender_id;constraint:OnDelete:CASCADE"`
	Interests         []MasterInterest `gorm:"many2many:user_interests;joinForeignKey:user_id;joinReferences:interest_id;constraint:OnDelete:CASCADE"`
	Languages         []MasterLanguage `gorm:"many2many:user_languages;joinForeignKey:user_id;joinReferences:language_id;constraint:OnDelete:CASCADE"`
}

func (u *User) GetMainPhotoProfile() *Photo {
	if u == nil || len(u.Photos) == 0 {
		return nil
	}
	for i := range u.Photos {
		if u.Photos[i].IsMain {
			return &u.Photos[i]
		}
	}
	return &u.Photos[0]
}

// BeforeCreate gives a new account its ID and a username made from its name
// (an email sign-up has no name yet: see UserService.UpdateProfile).
func (u *User) BeforeCreate(tx *gorm.DB) error {
	if err := u.BaseModel.BeforeCreate(tx); err != nil {
		return err
	}
	if u.Username != "" {
		return nil
	}
	name, err := username.Generate(u.FullName, func(candidate string) (bool, error) {
		return UsernameTaken(tx.Session(&gorm.Session{NewDB: true}), candidate)
	})
	if err != nil {
		return err
	}
	u.Username = name
	return nil
}

// UsernameTaken reports whether an account that is not deleted has name.
func UsernameTaken(db *gorm.DB, name string) (bool, error) {
	var n int64
	err := db.Model(&User{}).Where("username = ? AND deleted_at IS NULL", name).Count(&n).Error
	return n > 0, err
}

// AuthProvider is a Google or Apple account the user can sign in with. A
// user has at most one per provider, and a provider account belongs to one
// user.
type AuthProvider struct {
	BaseModel
	UserID         uuid.UUID `gorm:"type:uuid;index;uniqueIndex:idx_auth_providers_user_provider"`
	Provider       string    `gorm:"not null;uniqueIndex:idx_provider_user;uniqueIndex:idx_auth_providers_user_provider"`
	ProviderUserID string    `gorm:"not null;uniqueIndex:idx_provider_user"`
	// Email is the provider account's email when it was linked (for Apple,
	// possibly a Hide My Email address), shown in the app's settings.
	Email string `gorm:"not null;default:''"`
}

// Photo is a profile photo: an ordered link from a user to a Media file.
type Photo struct {
	BaseModel
	UserID    uuid.UUID `gorm:"type:uuid;index"`
	MediaID   uuid.UUID `gorm:"type:uuid;index"`
	IsMain    bool
	SortOrder int

	Media *Media `gorm:"foreignKey:MediaID"`
}

// Platform is where the app runs.
type Platform string

const (
	PlatformIOS     Platform = "ios"
	PlatformAndroid Platform = "android"
	PlatformWeb     Platform = "web"
)

// ParsePlatform returns the platform a client names, and whether it is one.
func ParsePlatform(s string) (Platform, bool) {
	switch p := Platform(s); p {
	case PlatformIOS, PlatformAndroid, PlatformWeb:
		return p, true
	}
	return "", false
}

// Device is one install of the app (a phone, a browser) a user signed in on.
// DeviceID is the app's own id for the install, stable across sign-ins.
type Device struct {
	BaseModel
	UserID      uuid.UUID `gorm:"type:uuid;index;uniqueIndex:idx_device_user"`
	DeviceID    string    `gorm:"uniqueIndex:idx_device_user"`
	Platform    Platform  `gorm:"type:varchar(10);not null"`
	DeviceName  string
	DeviceModel string
	OSVersion   string
	AppVersion  string
	UserAgent   string
	// FCMToken receives push notifications; nil when push is off on this device.
	FCMToken *string
	LastIP   string
	// LastLoginAt is the last sign-in or registration; LastSeenAt the last
	// request the device made.
	LastLoginAt time.Time
	LastSeenAt  time.Time
	// SignedOutAt is set when the device signed out (or was signed out); nil
	// while it is signed in.
	SignedOutAt *time.Time
}

type RefreshToken struct {
	BaseModel
	UserID    uuid.UUID  `gorm:"type:uuid;index"`
	DeviceID  uuid.UUID  `gorm:"type:uuid;index"`
	TokenHash string     `gorm:"uniqueIndex"`
	ExpiresAt time.Time  `gorm:"index"`
	RevokedAt *time.Time `gorm:"index"`
}

// Master Tables

type MasterGender struct {
	BaseModel
	Code     string `gorm:"uniqueIndex"`
	Name     string
	Icon     string
	IsActive bool `gorm:"default:true"`
}

type MasterRelationshipType struct {
	BaseModel
	Code     string `gorm:"uniqueIndex"`
	Name     string
	Icon     string
	IsActive bool `gorm:"default:true"`
}

type MasterInterest struct {
	BaseModel
	Name     string
	Icon     string
	IsActive bool `gorm:"default:true"`
}

type MasterLanguage struct {
	BaseModel
	Code     string `gorm:"uniqueIndex"`
	Name     string
	Icon     string
	IsActive bool `gorm:"default:true"`
}

// Pivot Tables

type UserInterestedGender struct {
	UserID   uuid.UUID `gorm:"primaryKey;type:uuid;index"`
	GenderID uuid.UUID `gorm:"primaryKey;type:uuid;index"`
}

type UserInterest struct {
	UserID     uuid.UUID `gorm:"primaryKey;type:uuid;index"`
	InterestID uuid.UUID `gorm:"primaryKey;type:uuid;index"`
}

type UserLanguage struct {
	UserID     uuid.UUID `gorm:"primaryKey;type:uuid;index"`
	LanguageID uuid.UUID `gorm:"primaryKey;type:uuid;index"`
}

type AppConfig struct {
	BaseModel
	Key         string `gorm:"uniqueIndex"`
	Value       string `gorm:"type:jsonb"`
	Description string
}

// Monetization Entities

type SubscriptionPlan struct {
	BaseModel
	Name     string `gorm:"uniqueIndex;not null" json:"name"`
	IsActive bool   `gorm:"default:true" json:"is_active"`
	// Rank orders the plans by tier (higher is more): a promotion never moves
	// a subscriber to a lower plan.
	Rank int `gorm:"not null;default:0" json:"rank"`

	Features []SubscriptionPlanFeature `gorm:"foreignKey:PlanID;constraint:OnDelete:CASCADE" json:"features"`
}

type SubscriptionPlanFeature struct {
	BaseModel
	PlanID       uuid.UUID `gorm:"type:uuid;uniqueIndex:idx_plan_feature;not null" json:"plan_id"`
	FeatureKey   string    `gorm:"uniqueIndex:idx_plan_feature;not null" json:"feature_key"`
	IsActive     bool      `gorm:"default:true" json:"is_active"`
	Category     string    `gorm:"type:varchar(50);default:'General'" json:"category"`
	Icon         string    `json:"icon"`
	DisplayTitle string    `json:"display_title"`
	IsConsumable bool      `gorm:"default:false" json:"is_consumable"`
	Amount       int       `gorm:"default:0" json:"amount"`
}

// SubscriptionSource is where a subscription came from.
type SubscriptionSource string

const (
	SubscriptionPaid  SubscriptionSource = "paid"
	SubscriptionAdmin SubscriptionSource = "admin"
	SubscriptionPromo SubscriptionSource = "promo"
)

type UserSubscription struct {
	SoftDeleteModel
	UserID    uuid.UUID `gorm:"type:uuid;uniqueIndex:idx_user_subs;not null" json:"user_id"`
	PlanID    uuid.UUID `gorm:"type:uuid;index;not null" json:"plan_id"`
	StartedAt time.Time `gorm:"index" json:"started_at"`
	ExpiredAt time.Time `gorm:"index" json:"expired_at"`
	IsActive  bool      `gorm:"default:true;index" json:"is_active"`
	// Source is where the subscription came from; PromotionID the promotion
	// when it was one, OrderID the purchase when it was paid.
	Source      SubscriptionSource `gorm:"type:varchar(10);not null" json:"source"`
	PromotionID *uuid.UUID         `gorm:"type:uuid" json:"promotion_id,omitempty"`
	OrderID     *uuid.UUID         `gorm:"type:uuid" json:"order_id,omitempty"`
	// StorePlatform is the store billing it (ios: App Store, android: Google
	// Play), nil for a web pass, a promotion or an admin grant; Renews whether
	// that store will renew it (the user can turn renewal off there).
	StorePlatform *Platform `gorm:"type:varchar(10)" json:"store_platform,omitempty"`
	Renews        bool      `gorm:"not null;default:false" json:"renews"`
	// CarriedDays are days the store subscription runs on after its billing
	// period: what was left of the plan it replaced (a web pass, a promo),
	// and days bought on the web while renewal was off. ExpiredAt includes
	// them; a renewal or the store ending it keeps them.
	CarriedDays int `gorm:"not null;default:0" json:"carried_days"`
	// RemindedFor is the end the user was last reminded of (the reminder
	// that a subscription that does not renew is about to end).
	RemindedFor *time.Time `json:"reminded_for,omitempty"`

	Plan *SubscriptionPlan `gorm:"foreignKey:PlanID" json:"plan,omitempty"`
}

type UserConsumable struct {
	BaseModel
	UserID     uuid.UUID  `gorm:"type:uuid;uniqueIndex:idx_user_cons;not null" json:"user_id"`
	ItemType   string     `gorm:"index;uniqueIndex:idx_user_cons;not null" json:"item_type"` // boost, crush
	Amount     int        `gorm:"default:0" json:"amount"`
	LastUsedAt *time.Time `gorm:"index" json:"last_used_at,omitempty"`
}
