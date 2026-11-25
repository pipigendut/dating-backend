package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// EventRepository stores events, their organizers, invites and participants.
type EventRepository interface {
	Create(ctx context.Context, event *entities.Event) error
	Save(ctx context.Context, event *entities.Event) error
	// Get returns an event with its cover and organizers (and their users),
	// or gorm.ErrRecordNotFound.
	Get(ctx context.Context, id uuid.UUID) (*entities.Event, error)
	List(ctx context.Context, filter EventFilter) ([]entities.Event, int64, error)
	// SetStatus moves an event to `to` if it is in one of `from`, stamping the
	// matching *_at column. It reports false when the event was not in `from`.
	SetStatus(ctx context.Context, id uuid.UUID, from []entities.EventStatus, to entities.EventStatus, at time.Time) (bool, error)
	// SetQuota sets the quota when it is within [active participants, max quota].
	// It reports false otherwise.
	SetQuota(ctx context.Context, id uuid.UUID, quota int) (bool, error)

	AddOrganizer(ctx context.Context, eventID, userID uuid.UUID, adminID *uuid.UUID) error
	RemoveOrganizer(ctx context.Context, eventID, userID uuid.UUID) (bool, error)
	IsOrganizer(ctx context.Context, eventID, userID uuid.UUID) (bool, error)

	// IsParticipant reports whether the entity takes part (and was not removed).
	IsParticipant(ctx context.Context, eventID, entityID uuid.UUID) (bool, error)
	CountParticipants(ctx context.Context, eventID uuid.UUID) (int64, error)
	// ListParticipants returns the active participants, newest first. With
	// HiddenFor set, entities blocked with it are left out.
	ListParticipants(ctx context.Context, filter ParticipantFilter) ([]EventParticipantRow, int64, error)
	// RemoveParticipant removes an active participant and reports whether
	// there was one.
	RemoveParticipant(ctx context.Context, eventID, entityID uuid.UUID, byUser, byAdmin *uuid.UUID, at time.Time) (bool, error)

	// CreateInvite stores an invite. It reports false, storing nothing, when
	// the person already has a pending direct invite to the event.
	CreateInvite(ctx context.Context, invite *entities.EventInvite) (bool, error)
	GetInvite(ctx context.Context, id uuid.UUID) (*entities.EventInvite, error)
	GetInviteByTokenHash(ctx context.Context, tokenHash string) (*entities.EventInvite, error)
	ListInvites(ctx context.Context, eventID uuid.UUID, page Page) ([]entities.EventInvite, int64, error)
	// RevokeInvite revokes a pending invite of the event and reports whether
	// there was one.
	RevokeInvite(ctx context.Context, eventID, inviteID uuid.UUID) (bool, error)
	// DeclineInvite declines a pending direct invite addressed to userID.
	DeclineInvite(ctx context.Context, inviteID, userID uuid.UUID, at time.Time) (bool, error)
	// AcceptInvite turns an invite into participation, atomically: the event
	// row is locked so two people accepting at once cannot pass the quota, and
	// a link can be used once.
	AcceptInvite(ctx context.Context, inviteID, userID, entityID uuid.UUID, at time.Time) (JoinOutcome, error)

	// MyEvents lists what a user sees under Events in the app.
	MyEvents(ctx context.Context, userID uuid.UUID, entityIDs []uuid.UUID, now time.Time) (MyEvents, error)
}

// JoinOutcome is the result of accepting an invite.
type JoinOutcome int

const (
	Joined             JoinOutcome = iota
	JoinInviteUnusable             // not pending, expired, revoked, or not addressed to the user
	JoinEventClosed                // the event is a draft or cancelled
	JoinEventFull                  // the quota is reached
	JoinAlreadyMember              // already an active participant
	JoinIsOrganizer                // organizers do not take part
)

type EventFilter struct {
	Status entities.EventStatus
	Search string
	Page   Page
}

type ParticipantFilter struct {
	EventID uuid.UUID
	// HiddenFor is the viewer: it is left out, and so is anyone blocked with it.
	HiddenFor *uuid.UUID
	Page      Page
}

// EventParticipantRow is a participant with what the list shows.
type EventParticipantRow struct {
	EntityID   uuid.UUID
	EntityType string
	UserID     *uuid.UUID
	Name       string
	Age        int
	VerifiedAt *time.Time
	JoinedAt   time.Time
	// Photo is the user's main photo, when there is one.
	Photo *entities.Media `gorm:"-"`
}

// MyEvents is a user's events: invitations waiting for an answer, events they
// take part in, and events they organize.
type MyEvents struct {
	Invitations   []entities.EventInvite // with Event loaded
	Participating []entities.Event
	Organizing    []entities.Event
}
