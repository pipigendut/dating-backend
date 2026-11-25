package entities

import (
	"time"

	"github.com/google/uuid"
)

// EventStatus is where an event is. Organizers (or admins) move it by hand;
// StartsAt and EndsAt are only what was announced.
type EventStatus string

const (
	EventStatusDraft     EventStatus = "draft"     // being prepared by an admin; invisible in the app
	EventStatusPublished EventStatus = "published" // announced: organizers can invite
	EventStatusOngoing   EventStatus = "ongoing"   // running: likes and comments are open
	EventStatusEnded     EventStatus = "ended"     // over: everything is read-only
	EventStatusCancelled EventStatus = "cancelled" // called off by an admin
)

// Event is an isolated space with its own participants, run by organizers.
type Event struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
	Title        string
	Description  string
	Location     string
	CoverMediaID *uuid.UUID `gorm:"type:uuid"`
	StartsAt     time.Time
	EndsAt       time.Time
	Status       EventStatus
	Quota        int
	MaxQuota     int
	// The event's theme in the app, as #RRGGBB.
	PrimaryColor   string
	SecondaryColor string
	// ParticipantKind is who takes part: EntityTypeUser for now.
	ParticipantKind  EntityType
	Settings         map[string]any `gorm:"serializer:json;type:jsonb"`
	CreatedByAdminID *uuid.UUID     `gorm:"type:uuid"`
	PublishedAt      *time.Time
	StartedAt        *time.Time
	EndedAt          *time.Time
	CancelledAt      *time.Time

	Cover      *Media           `gorm:"foreignKey:CoverMediaID"`
	Organizers []EventOrganizer `gorm:"foreignKey:EventID"`
}

func (Event) TableName() string { return "events" }

// IsVisibleInApp reports whether members can see the event in the app.
func (e *Event) IsVisibleInApp() bool {
	return e.Status != EventStatusDraft
}

// AcceptsMembers reports whether invites can be sent and accepted: from
// publication on, even after the event ended (it is then read-only).
func (e *Event) AcceptsMembers() bool {
	return e.Status == EventStatusPublished || e.Status == EventStatusOngoing || e.Status == EventStatusEnded
}

type EventOrganizer struct {
	EventID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	UserID         uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt      time.Time
	AddedByAdminID *uuid.UUID `gorm:"type:uuid"`

	User *User `gorm:"foreignKey:UserID"`
}

func (EventOrganizer) TableName() string { return "event_organizers" }

type EventInviteKind string

const (
	EventInviteDirect EventInviteKind = "direct" // to one account
	EventInviteLink   EventInviteKind = "link"   // a single-use link
)

type EventInviteStatus string

const (
	EventInvitePending  EventInviteStatus = "pending"
	EventInviteAccepted EventInviteStatus = "accepted"
	EventInviteDeclined EventInviteStatus = "declined"
	EventInviteRevoked  EventInviteStatus = "revoked"
)

// EventInviteTTL is how long an invite can be used.
const EventInviteTTL = 7 * 24 * time.Hour

type EventInvite struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt     time.Time
	EventID       uuid.UUID  `gorm:"type:uuid"`
	InviterUserID *uuid.UUID `gorm:"type:uuid"`
	Kind          EventInviteKind
	InviteeUserID *uuid.UUID `gorm:"type:uuid"`
	// TokenHash is the SHA-256 of a link's token; the token itself is never stored.
	TokenHash    *string
	Status       EventInviteStatus
	ExpiresAt    time.Time
	RespondedAt  *time.Time
	UsedByUserID *uuid.UUID `gorm:"type:uuid"`

	Event   *Event `gorm:"foreignKey:EventID"`
	Invitee *User  `gorm:"foreignKey:InviteeUserID"`
	UsedBy  *User  `gorm:"foreignKey:UsedByUserID"`
}

func (EventInvite) TableName() string { return "event_invites" }

// IsUsable reports whether the invite can still be accepted at now.
func (i *EventInvite) IsUsable(now time.Time) bool {
	return i.Status == EventInvitePending && now.Before(i.ExpiresAt)
}

// EventParticipant is an entity (a user now) taking part in an event.
type EventParticipant struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey"`
	EventID          uuid.UUID `gorm:"type:uuid"`
	EntityID         uuid.UUID `gorm:"type:uuid"`
	JoinedAt         time.Time
	InviteID         *uuid.UUID `gorm:"type:uuid"`
	RemovedAt        *time.Time
	RemovedByUserID  *uuid.UUID `gorm:"type:uuid"`
	RemovedByAdminID *uuid.UUID `gorm:"type:uuid"`

	Entity *Entity `gorm:"foreignKey:EntityID"`
}

func (EventParticipant) TableName() string { return "event_participants" }

// EventLike is a participant liking another, once.
type EventLike struct {
	EventID       uuid.UUID `gorm:"type:uuid;primaryKey"`
	LikerEntityID uuid.UUID `gorm:"type:uuid;primaryKey"`
	LikedEntityID uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt     time.Time
}

func (EventLike) TableName() string { return "event_likes" }

// EventMatch is a mutual like; Entity1ID < Entity2ID.
type EventMatch struct {
	ID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt time.Time
	EventID   uuid.UUID `gorm:"type:uuid"`
	Entity1ID uuid.UUID `gorm:"type:uuid"`
	Entity2ID uuid.UUID `gorm:"type:uuid"`
}

func (EventMatch) TableName() string { return "event_matches" }

// MaxEventCommentLength bounds a comment, in characters.
const MaxEventCommentLength = 1000

// EventComment is a comment on a participant's profile, or a reply to one
// (ParentID, always a top-level comment).
type EventComment struct {
	ID               uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt        time.Time
	EventID          uuid.UUID  `gorm:"type:uuid"`
	TargetEntityID   uuid.UUID  `gorm:"type:uuid"`
	AuthorUserID     uuid.UUID  `gorm:"type:uuid"`
	ParentID         *uuid.UUID `gorm:"type:uuid"`
	Body             string
	DeletedAt        *time.Time
	DeletedByUserID  *uuid.UUID `gorm:"type:uuid"`
	DeletedByAdminID *uuid.UUID `gorm:"type:uuid"`

	Author *User `gorm:"foreignKey:AuthorUserID"`
}

func (EventComment) TableName() string { return "event_comments" }

// EventResult is a participant's place in the frozen ranking.
type EventResult struct {
	EventID   uuid.UUID `gorm:"type:uuid;primaryKey"`
	EntityID  uuid.UUID `gorm:"type:uuid;primaryKey"`
	Likes     int
	Rank      int
	ReachedAt time.Time
}

func (EventResult) TableName() string { return "event_results" }
