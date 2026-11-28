package entities

import (
	"time"

	"github.com/google/uuid"
)

// AnnouncementFrequency is how often a user is shown an announcement.
type AnnouncementFrequency string

const (
	// AnnouncementOnce: shown until the user has seen it once.
	AnnouncementOnce AnnouncementFrequency = "once"
	// AnnouncementDaily: shown again a day after the user last saw it.
	AnnouncementDaily AnnouncementFrequency = "daily"
	// AnnouncementEveryOpen: shown every time the app asks.
	AnnouncementEveryOpen AnnouncementFrequency = "every_open"
)

// AnnouncementAudience is who an announcement is for.
type AnnouncementAudience string

const (
	AnnouncementAll AnnouncementAudience = "all"
	// AnnouncementFree: users without an active subscription.
	AnnouncementFree AnnouncementAudience = "free"
	// AnnouncementPremium: users with an active subscription.
	AnnouncementPremium AnnouncementAudience = "premium"
	// AnnouncementNewUsers: users registered in the last NewUserDays days.
	AnnouncementNewUsers AnnouncementAudience = "new_users"
)

// NewUserDays is how long after registering a user counts as new for the
// new_users audience.
const NewUserDays = 7

// Announcement is news shown to app users in a popup: what's new, events,
// changes. It is written from the dashboard.
type Announcement struct {
	BaseModel
	Title string `gorm:"type:varchar(80);not null"`
	Body  string `gorm:"type:varchar(500);not null"`
	// MediaID is an image uploaded from the dashboard.
	MediaID *uuid.UUID `gorm:"type:uuid"`
	Media   *Media     `gorm:"foreignKey:MediaID"`
	// CTALabel and CTATarget are set together: the button's text, and where
	// it leads (an app:// destination the app knows, or an https:// URL).
	CTALabel  *string `gorm:"column:cta_label;type:varchar(30)"`
	CTATarget *string `gorm:"column:cta_target"`
	StartsAt  *time.Time
	EndsAt    *time.Time
	Frequency AnnouncementFrequency `gorm:"type:varchar(20);not null"`
	Audience  AnnouncementAudience  `gorm:"type:varchar(20);not null"`
	// Priority orders what the app shows: higher first.
	Priority int  `gorm:"not null"`
	IsActive bool `gorm:"not null"`
}

// AnnouncementView records when a user last saw an announcement.
type AnnouncementView struct {
	AnnouncementID uuid.UUID `gorm:"type:uuid;primaryKey"`
	UserID         uuid.UUID `gorm:"type:uuid;primaryKey"`
	SeenAt         time.Time `gorm:"not null"`
}
