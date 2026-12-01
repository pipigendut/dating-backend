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

// EventVisibility is who can find an event in the app.
type EventVisibility string

const (
	// EventPublic: listed for everyone, who can request to join.
	EventPublic EventVisibility = "public"
	// EventPrivate: listed only for its participants, invitees and
	// organizers; reached otherwise through its share link.
	EventPrivate EventVisibility = "private"
)

// Event is an isolated space with its own participants, run by organizers.
type Event struct {
	ID          uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt   time.Time
	UpdatedAt   time.Time
	Title       string
	Description string
	Location    string
	// City is where it happens, for filtering ("Jakarta"); Location is the
	// venue or address.
	City         string
	CoverMediaID *uuid.UUID `gorm:"type:uuid"`
	StartsAt     time.Time
	EndsAt       time.Time
	Status       EventStatus
	Quota        int
	MaxQuota     int
	Visibility   EventVisibility
	// ShareToken is the event's reusable share link (weblinks.EventShare):
	// whoever opens it can request to join. Organizers replace it to stop a
	// link that went too far; nil until first asked for.
	ShareToken *string
	// InviteCode is the event's invite code (see package invitecode): someone
	// who types it in the app can request to join. Organizers replace it to
	// stop a code that went too far; nil until first asked for.
	InviteCode *string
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

// TakesRequests reports whether people can ask to join: while it is
// announced or running.
func (e *Event) TakesRequests() bool {
	return e.Status == EventStatusPublished || e.Status == EventStatusOngoing
}

type EventOrganizer struct {
	EventID        uuid.UUID `gorm:"type:uuid;primaryKey"`
	UserID         uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt      time.Time
	AddedByAdminID *uuid.UUID `gorm:"type:uuid"`

	User *User `gorm:"foreignKey:UserID"`
}

func (EventOrganizer) TableName() string { return "event_organizers" }

type EventInviteStatus string

const (
	EventInvitePending  EventInviteStatus = "pending"
	EventInviteAccepted EventInviteStatus = "accepted"
	EventInviteDeclined EventInviteStatus = "declined"
	EventInviteRevoked  EventInviteStatus = "revoked"
)

// EventInviteTTL is how long an invite can be used.
const EventInviteTTL = 7 * 24 * time.Hour

// EventInvite is an organizer inviting one account (by its username): it
// joins as soon as it accepts.
type EventInvite struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt     time.Time
	EventID       uuid.UUID  `gorm:"type:uuid"`
	InviterUserID *uuid.UUID `gorm:"type:uuid"`
	InviteeUserID uuid.UUID  `gorm:"type:uuid"`
	Status        EventInviteStatus
	ExpiresAt     time.Time
	RespondedAt   *time.Time

	Event   *Event `gorm:"foreignKey:EventID"`
	Invitee *User  `gorm:"foreignKey:InviteeUserID"`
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
	InviteID         *uuid.UUID `gorm:"type:uuid"` // joined by accepting this invite
	JoinRequestID    *uuid.UUID `gorm:"type:uuid"` // or by this request being approved
	RemovedAt        *time.Time
	RemovedByUserID  *uuid.UUID `gorm:"type:uuid"`
	RemovedByAdminID *uuid.UUID `gorm:"type:uuid"`

	Entity *Entity `gorm:"foreignKey:EntityID"`
}

func (EventParticipant) TableName() string { return "event_participants" }

type EventJoinRequestStatus string

const (
	EventRequestPending   EventJoinRequestStatus = "pending"
	EventRequestApproved  EventJoinRequestStatus = "approved"
	EventRequestRejected  EventJoinRequestStatus = "rejected"
	EventRequestCancelled EventJoinRequestStatus = "cancelled"
)

// EventJoinRequestVia is where a request was made from.
type EventJoinRequestVia string

const (
	EventRequestViaList EventJoinRequestVia = "list" // a public event, from the app
	EventRequestViaLink EventJoinRequestVia = "link" // the event's share link
	EventRequestViaCode EventJoinRequestVia = "code" // the event's invite code
)

// EventJoinRequest is someone asking to join; an organizer approves it (they
// join) or rejects it (they can ask again after a cooldown). One pending per
// person and event.
type EventJoinRequest struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt       time.Time
	EventID         uuid.UUID `gorm:"type:uuid"`
	UserID          uuid.UUID `gorm:"type:uuid"`
	Via             EventJoinRequestVia
	Status          EventJoinRequestStatus
	DecidedAt       *time.Time
	DecidedByUserID *uuid.UUID `gorm:"type:uuid"`

	User *User `gorm:"foreignKey:UserID"`
}

func (EventJoinRequest) TableName() string { return "event_join_requests" }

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
