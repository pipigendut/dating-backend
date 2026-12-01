package admindto

import (
	"time"

	"github.com/google/uuid"
)

type SaveEventRequest struct {
	Title          string    `json:"title" binding:"required"`
	Description    string    `json:"description"`
	Location       string    `json:"location"`
	City           string    `json:"city"`
	StartsAt       time.Time `json:"starts_at" binding:"required"`
	EndsAt         time.Time `json:"ends_at" binding:"required"`
	Quota          int       `json:"quota" binding:"required"`
	MaxQuota       int       `json:"max_quota" binding:"required"`
	PrimaryColor   string    `json:"primary_color" binding:"required"`
	SecondaryColor string    `json:"secondary_color" binding:"required"`
	// Visibility: public (listed in the app, people request to join) or
	// private (invitations and the share link only).
	Visibility   string     `json:"visibility" binding:"required,oneof=public private"`
	CoverMediaID *uuid.UUID `json:"cover_media_id"`
}

type EventOrganizerRequest struct {
	UserID uuid.UUID `json:"user_id" binding:"required"`
}

type EventOrganizerResponse struct {
	UserID  uuid.UUID `json:"user_id"`
	Name    string    `json:"name"`
	Email   string    `json:"email"`
	AddedAt time.Time `json:"added_at"`
}

type EventResponse struct {
	ID               uuid.UUID                `json:"id"`
	Title            string                   `json:"title"`
	Description      string                   `json:"description"`
	Location         string                   `json:"location"`
	City             string                   `json:"city"`
	Cover            *MediaResponse           `json:"cover,omitempty"`
	StartsAt         time.Time                `json:"starts_at"`
	EndsAt           time.Time                `json:"ends_at"`
	Status           string                   `json:"status"`
	Quota            int                      `json:"quota"`
	MaxQuota         int                      `json:"max_quota"`
	PrimaryColor     string                   `json:"primary_color"`
	SecondaryColor   string                   `json:"secondary_color"`
	Visibility       string                   `json:"visibility"`
	ParticipantKind  string                   `json:"participant_kind"`
	ParticipantCount *int64                   `json:"participant_count,omitempty"`
	Organizers       []EventOrganizerResponse `json:"organizers,omitempty"`
	CreatedAt        time.Time                `json:"created_at"`
	PublishedAt      *time.Time               `json:"published_at,omitempty"`
	StartedAt        *time.Time               `json:"started_at,omitempty"`
	EndedAt          *time.Time               `json:"ended_at,omitempty"`
	CancelledAt      *time.Time               `json:"cancelled_at,omitempty"`
}

type EventParticipantResponse struct {
	EntityID   uuid.UUID  `json:"entity_id"`
	Type       string     `json:"type"`
	UserID     *uuid.UUID `json:"user_id,omitempty"`
	Name       string     `json:"name"`
	Age        int        `json:"age"`
	PhotoURL   string     `json:"photo_url,omitempty"`
	IsVerified bool       `json:"is_verified"`
	JoinedAt   time.Time  `json:"joined_at"`
}

type EventPerson struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"name"`
}

type EventInviteResponse struct {
	ID        uuid.UUID    `json:"id"`
	Status    string       `json:"status"`
	Expired   bool         `json:"expired"`
	CreatedAt time.Time    `json:"created_at"`
	ExpiresAt time.Time    `json:"expires_at"`
	Invitee   *EventPerson `json:"invitee,omitempty"`
}

type EventResultResponse struct {
	Rank      int        `json:"rank"`
	Likes     int        `json:"likes"`
	EntityID  uuid.UUID  `json:"entity_id"`
	UserID    *uuid.UUID `json:"user_id,omitempty"`
	Name      string     `json:"name"`
	PhotoURL  string     `json:"photo_url,omitempty"`
	ReachedAt time.Time  `json:"reached_at"`
}

type EventCommentResponse struct {
	ID        uuid.UUID   `json:"id"`
	ParentID  *uuid.UUID  `json:"parent_id,omitempty"`
	Body      string      `json:"body"`
	CreatedAt time.Time   `json:"created_at"`
	Author    EventPerson `json:"author"`
	// Target is the participant whose profile it is on.
	TargetEntityID uuid.UUID  `json:"target_entity_id"`
	TargetName     string     `json:"target_name"`
	DeletedAt      *time.Time `json:"deleted_at,omitempty"`
	DeletedBy      string     `json:"deleted_by,omitempty"` // admin, organizer or participant
}
