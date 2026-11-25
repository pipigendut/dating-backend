package entities

import (
	"time"

	"github.com/google/uuid"
)

// ReportReason is why a user reported someone.
type ReportReason string

const (
	ReportReasonFakeProfile          ReportReason = "fake_profile"
	ReportReasonInappropriateContent ReportReason = "inappropriate_content"
	ReportReasonHarassment           ReportReason = "harassment"
	ReportReasonScam                 ReportReason = "scam"
	ReportReasonUnderage             ReportReason = "underage"
	ReportReasonOther                ReportReason = "other"
)

// ReportReasons lists every reason, in the order the app shows them.
var ReportReasons = []ReportReason{
	ReportReasonFakeProfile,
	ReportReasonInappropriateContent,
	ReportReasonHarassment,
	ReportReasonScam,
	ReportReasonUnderage,
	ReportReasonOther,
}

// IsValid reports whether r is one of ReportReasons.
func (r ReportReason) IsValid() bool {
	for _, v := range ReportReasons {
		if r == v {
			return true
		}
	}
	return false
}

// ReportStatus is where a report is in moderation.
type ReportStatus string

const (
	ReportStatusOpen      ReportStatus = "open"
	ReportStatusDismissed ReportStatus = "dismissed"
	ReportStatusActioned  ReportStatus = "actioned"
)

// UserReport is a user reporting another user or a group to the moderators.
type UserReport struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt        time.Time
	UpdatedAt        time.Time
	ReporterUserID   uuid.UUID       `gorm:"type:uuid;not null"`
	ReportedEntityID uuid.UUID       `gorm:"type:uuid;not null"`
	Reason           ReportReason    `gorm:"type:varchar(40);not null"`
	Details          string          `gorm:"type:text;not null;default:''"`
	ConversationID   *uuid.UUID      `gorm:"type:uuid"`
	Evidence         []ReportMessage `gorm:"serializer:json;type:jsonb"`
	Status           ReportStatus    `gorm:"type:varchar(20);not null;default:'open'"`

	// A copy of the target taken when the report was filed, so the report
	// still makes sense after the user or group is gone (ReportedEntityID
	// may then point nowhere): its type, name and the users behind it.
	TargetType    string      `gorm:"type:varchar(20);not null;default:''"`
	TargetName    string      `gorm:"type:text;not null;default:''"`
	TargetUserIDs []uuid.UUID `gorm:"serializer:json;type:jsonb;not null;default:'[]'"`

	// Set when reported from inside an event.
	EventID        *uuid.UUID `gorm:"type:uuid"`
	EventCommentID *uuid.UUID `gorm:"type:uuid"`

	ResolvedAt        *time.Time
	ResolvedByAdminID *uuid.UUID `gorm:"type:uuid"`
	ResolutionNote    string     `gorm:"type:text;not null;default:''"`
	ActionUserID      *uuid.UUID `gorm:"type:uuid"`
}

func (UserReport) TableName() string { return "user_reports" }

// ReportMessage is a chat message copied into a report as evidence. Photos and
// videos are recorded by type only; their files are not copied.
type ReportMessage struct {
	SenderID   uuid.UUID `json:"sender_id"`
	SenderName string    `json:"sender_name"`
	Type       string    `json:"type"`
	Content    string    `json:"content,omitempty"`
	SentAt     time.Time `json:"sent_at"`
}
