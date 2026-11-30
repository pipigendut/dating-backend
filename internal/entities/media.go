package entities

import (
	"time"

	"github.com/google/uuid"
)

// MediaKind is the broad type of a media file, derived from its MIME type.
type MediaKind string

const (
	MediaKindImage MediaKind = "image"
	MediaKindGIF   MediaKind = "gif"
	MediaKindVideo MediaKind = "video"
	MediaKindAudio MediaKind = "audio"
	MediaKindFile  MediaKind = "file"
)

// MediaPurpose names the feature a media file was uploaded for. Each purpose
// has an upload policy (allowed types, size limit, visibility) in the media
// service.
type MediaPurpose string

const (
	MediaPurposeProfilePhoto       MediaPurpose = "profile_photo"
	MediaPurposeChatAttachment     MediaPurpose = "chat_attachment"
	MediaPurposeVerificationSelfie MediaPurpose = "verification_selfie"
	MediaPurposeAnnouncementImage  MediaPurpose = "announcement_image"
	MediaPurposeEventCover         MediaPurpose = "event_cover"
	MediaPurposePaymentMethodIcon  MediaPurpose = "payment_method_icon"
)

type MediaVisibility string

const (
	// MediaVisibilityPublic files are served from a stable public URL.
	MediaVisibilityPublic MediaVisibility = "public"
	// MediaVisibilityPrivate files are only reachable through short-lived signed URLs.
	MediaVisibilityPrivate MediaVisibility = "private"
)

type MediaStatus string

const (
	// MediaStatusPending: an upload URL was issued but the upload is not confirmed.
	MediaStatusPending MediaStatus = "pending"
	// MediaStatusReady: the object exists in storage and passed validation.
	MediaStatusReady MediaStatus = "ready"
)

// MediaStorageExternal marks a media row whose ObjectKey is a full URL hosted
// by someone else (for example a Google account picture). Nothing is stored or
// deleted on our side for these.
const MediaStorageExternal = "external"

// Media is the single record of a file for every feature. Feature tables
// (photos, messages, announcements, ...) reference it by ID instead of keeping
// their own URL columns.
type Media struct {
	BaseModel
	OwnerID    *uuid.UUID      `gorm:"type:uuid;index" json:"owner_id"`
	Purpose    MediaPurpose    `gorm:"type:varchar(50);index" json:"purpose"`
	Kind       MediaKind       `gorm:"type:varchar(20)" json:"kind"`
	Visibility MediaVisibility `gorm:"type:varchar(20)" json:"visibility"`
	Status     MediaStatus     `gorm:"type:varchar(20);index" json:"status"`

	// Where the file lives. Storage is the name of a configured storage (see
	// providers/storage), so files stay readable when the default storage changes.
	Storage   string `gorm:"type:varchar(50)" json:"storage"`
	Bucket    string `json:"bucket"`
	ObjectKey string `json:"object_key"`

	MimeType   string `gorm:"type:varchar(100)" json:"mime_type"`
	SizeBytes  int64  `json:"size_bytes"`
	Width      *int   `json:"width,omitempty"`
	Height     *int   `json:"height,omitempty"`
	DurationMs *int   `json:"duration_ms,omitempty"`

	// BlurredPreview is the image's stand-in where it must not be shown, a
	// tiny JPEG data URL (see imagepreview), made the first time it is needed.
	BlurredPreview string `gorm:"not null;default:''" json:"-"`

	// AttachedAt is set once a feature references this media. Rows that stay
	// unattached are abandoned uploads and get purged.
	AttachedAt *time.Time `gorm:"index" json:"attached_at,omitempty"`
}

func (Media) TableName() string { return "media" }

// IsExternal reports whether the file is hosted outside our storages.
func (m *Media) IsExternal() bool { return m.Storage == MediaStorageExternal }
