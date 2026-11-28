package admindto

import (
	"time"

	"github.com/google/uuid"
)

// SaveAnnouncementRequest creates or edits an announcement. media_id is an
// upload with purpose announcement_image (null: no image). cta_label and
// cta_target are both given or both empty; cta_target is one of the app
// targets in /meta (announcement_app_targets) or an https:// URL. An empty
// frequency is once, an empty audience all.
type SaveAnnouncementRequest struct {
	Title     string     `json:"title" example:"Speed dating is here"`
	Body      string     `json:"body" example:"Join our first event in Jakarta this Saturday."`
	MediaID   *uuid.UUID `json:"media_id"`
	CTALabel  string     `json:"cta_label" example:"See events"`
	CTATarget string     `json:"cta_target" example:"app://events"`
	StartsAt  *time.Time `json:"starts_at"`
	EndsAt    *time.Time `json:"ends_at"`
	Frequency string     `json:"frequency" enums:"once,daily,every_open"`
	Audience  string     `json:"audience" enums:"all,free,premium,new_users"`
	Priority  int        `json:"priority"`
	IsActive  bool       `json:"is_active"`
}

type AnnouncementResponse struct {
	ID        uuid.UUID      `json:"id"`
	Title     string         `json:"title"`
	Body      string         `json:"body"`
	ImageURL  *string        `json:"image_url"`
	Media     *MediaResponse `json:"media,omitempty"`
	CTALabel  *string        `json:"cta_label"`
	CTATarget *string        `json:"cta_target"`
	StartsAt  *time.Time     `json:"starts_at"`
	EndsAt    *time.Time     `json:"ends_at"`
	Frequency string         `json:"frequency" enums:"once,daily,every_open"`
	Audience  string         `json:"audience" enums:"all,free,premium,new_users"`
	Priority  int            `json:"priority"`
	IsActive  bool           `json:"is_active"`
	// Status is derived: paused (not active), scheduled, running or ended.
	Status string `json:"status" enums:"paused,scheduled,running,ended"`
	// ViewCount is how many users have seen it.
	ViewCount int64     `json:"view_count"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}
