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
	// OngoingOrganizedTitles returns the titles of the running events the
	// user organizes.
	OngoingOrganizedTitles(ctx context.Context, userID uuid.UUID) ([]string, error)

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
	// ParticipantUserIDs returns the users behind the active participants.
	ParticipantUserIDs(ctx context.Context, eventID uuid.UUID) ([]uuid.UUID, error)
	// EntityUserIDs returns the users behind an entity.
	EntityUserIDs(ctx context.Context, entityID uuid.UUID) ([]uuid.UUID, error)

	// Like records liker liking liked. A like that makes the pair mutual
	// creates their match and its chat, in the same transaction.
	Like(ctx context.Context, eventID, liker, liked uuid.UUID, at time.Time) (LikeResult, error)
	// Unlike removes a like; if the pair had matched, the match goes and its
	// chat ends (hidden for both, messages kept like after an unmatch).
	Unlike(ctx context.Context, eventID, liker, liked uuid.UUID, at time.Time) (UnlikeResult, error)
	// LikedBy returns which of the given entities liker liked.
	LikedBy(ctx context.Context, eventID, liker uuid.UUID, entityIDs []uuid.UUID) (map[uuid.UUID]bool, error)
	// MatchBetween returns the pair's match and chat, if they matched.
	MatchBetween(ctx context.Context, eventID, a, b uuid.UUID) (*EventMatchRow, error)
	// Matches lists an entity's matches in the event, newest first.
	Matches(ctx context.Context, eventID, entityID uuid.UUID) ([]EventMatchRow, error)

	CreateComment(ctx context.Context, comment *entities.EventComment) error
	GetComment(ctx context.Context, id uuid.UUID) (*entities.EventComment, error)
	// ListComments returns the top-level comments on a participant's profile,
	// oldest first, each with its replies.
	ListComments(ctx context.Context, filter CommentFilter) ([]EventCommentRow, int64, error)
	// ListEventComments returns every comment of the event, newest first, for
	// moderation (deleted ones included).
	ListEventComments(ctx context.Context, eventID uuid.UUID, page Page) ([]EventCommentRow, int64, error)
	DeleteComment(ctx context.Context, id uuid.UUID, byUser, byAdmin *uuid.UUID, at time.Time) (bool, error)

	// Results returns the frozen ranking, by rank.
	Results(ctx context.Context, eventID uuid.UUID, page Page) ([]EventResultRow, int64, error)
	// ResultFor returns one participant's place, or nil.
	ResultFor(ctx context.Context, eventID, entityID uuid.UUID) (*EventResultRow, error)
}

type LikeResult struct {
	// Closed: the event is not running (nothing was changed).
	Closed bool
	// Created: a new like (false when it already existed).
	Created bool
	// Match is set when this like made a new match.
	Match          *entities.EventMatch
	ConversationID uuid.UUID
}

type UnlikeResult struct {
	// Closed: the event is not running (nothing was changed).
	Closed  bool
	Removed bool
	// MatchEnded: the pair had matched; the match and its chat ended.
	MatchEnded     bool
	ConversationID uuid.UUID
}

// EventPersonRow is someone in an event, with what lists show.
type EventPersonRow struct {
	EntityID    uuid.UUID
	UserID      *uuid.UUID
	Name        string
	DateOfBirth *time.Time
	VerifiedAt  *time.Time
	Photo       *entities.Media `gorm:"-"`
}

type EventMatchRow struct {
	EventPersonRow
	MatchID        uuid.UUID
	MatchedAt      time.Time
	ConversationID *uuid.UUID
	LastMessage    string
	LastMessageAt  *time.Time
}

type CommentFilter struct {
	EventID        uuid.UUID
	TargetEntityID uuid.UUID
	// HiddenFor leaves out comments by anyone blocked with this entity.
	HiddenFor *uuid.UUID
	Page      Page
}

type EventCommentRow struct {
	entities.EventComment
	AuthorName     string
	AuthorEntityID uuid.UUID
	AuthorPhoto    *entities.Media `gorm:"-"`
	TargetName     string
	Replies        []EventCommentRow `gorm:"-"`
}

type EventResultRow struct {
	EventPersonRow
	Likes     int
	Rank      int
	ReachedAt time.Time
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
	EntityID    uuid.UUID
	EntityType  string
	UserID      *uuid.UUID
	Name        string
	DateOfBirth *time.Time
	VerifiedAt  *time.Time
	JoinedAt    time.Time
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
