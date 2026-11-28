package admindto

import (
	"time"

	"github.com/google/uuid"
)

// UserDevice is an install of the app a user signed in on. The push token
// itself is not shown, only whether there is one.
type UserDevice struct {
	ID          uuid.UUID  `json:"id"`
	DeviceID    string     `json:"device_id"`
	Platform    string     `json:"platform" enums:"ios,android,web"`
	DeviceName  string     `json:"device_name"`
	DeviceModel string     `json:"device_model"`
	OSVersion   string     `json:"os_version"`
	AppVersion  string     `json:"app_version"`
	UserAgent   string     `json:"user_agent"`
	LastIP      string     `json:"last_ip"`
	Push        bool       `json:"push"`
	FirstSeenAt time.Time  `json:"first_seen_at"`
	LastLoginAt time.Time  `json:"last_login_at"`
	LastSeenAt  time.Time  `json:"last_seen_at"`
	SignedOutAt *time.Time `json:"signed_out_at"`
}
