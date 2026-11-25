package admindto

import (
	"time"

	"github.com/google/uuid"
)

// ReportResponse is a report in the moderation queue.
type ReportResponse struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Status    string    `json:"status"` // open, dismissed or actioned
	Reason    string    `json:"reason"`
	Details   string    `json:"details"`

	Reporter ReportPerson `json:"reporter"`
	// ReporterTotal counts every report the reporter filed.
	ReporterTotal int64 `json:"reporter_total"`

	Target ReportTarget `json:"target"`
	// OpenOnTarget counts open reports on the same user or group, from anyone.
	OpenOnTarget int64 `json:"open_on_target"`

	FromChat bool `json:"from_chat"`
	// Event is set when the report came from inside an event; FromComment
	// when it reports a comment there (the comment is the evidence).
	Event       *ReportEvent `json:"event,omitempty"`
	FromComment bool         `json:"from_comment"`

	ResolvedAt     *time.Time    `json:"resolved_at,omitempty"`
	ResolvedBy     string        `json:"resolved_by,omitempty"`
	ResolutionNote string        `json:"resolution_note,omitempty"`
	ActionUser     *ReportPerson `json:"action_user,omitempty"`
}

// ReportDetailResponse adds the evidence and the people behind the target.
type ReportDetailResponse struct {
	ReportResponse
	Evidence []ReportMessage `json:"evidence"`
	// Members are the reported user, or the members of the reported group.
	Members []UserListItem `json:"members"`
}

type ReportPerson struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"name"`
}

type ReportTarget struct {
	EntityID uuid.UUID  `json:"entity_id"`
	Type     string     `json:"type"`              // user or group
	UserID   *uuid.UUID `json:"user_id,omitempty"` // set for a user
	Name     string     `json:"name"`
	// Deleted: the group was disbanded or the account deleted since; the
	// name is the one it had when reported.
	Deleted bool `json:"deleted"`
}

type ReportMessage struct {
	SenderID   uuid.UUID `json:"sender_id"`
	SenderName string    `json:"sender_name"`
	// FromReporter marks messages the reporter sent.
	FromReporter bool      `json:"from_reporter"`
	Type         string    `json:"type"`
	Content      string    `json:"content,omitempty"`
	SentAt       time.Time `json:"sent_at"`
}

// ReportActionResponse tells how many open reports an action closed.
type ReportActionResponse struct {
	ReportsClosed int64 `json:"reports_closed"`
}

type ReportEvent struct {
	ID    uuid.UUID `json:"id"`
	Title string    `json:"title"`
}
