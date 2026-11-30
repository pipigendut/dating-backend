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
	ListInvites(ctx context.Context, eventID uuid.UUID, page Page) ([]entities.EventInvite, int64, error)
	// RevokeInvite revokes a pending invite of the event and reports whether
	// there was one.
	RevokeInvite(ctx context.Context, eventID, inviteID uuid.UUID) (bool, error)
	// DeclineInvite declines a pending direct invite addressed to userID.
	DeclineInvite(ctx context.Context, inviteID, userID uuid.UUID, at time.Time) (bool, error)
	// AcceptInvite turns an invite into participation, atomically: the event
	// row is locked so two people accepting at once cannot pass the quota.
	AcceptInvite(ctx context.Context, inviteID, userID, entityID uuid.UUID, at time.Time) (JoinOutcome, error)

	// MyEvents lists what a user sees under Events in the app.
	MyEvents(ctx context.Context, userID uuid.UUID, entityIDs []uuid.UUID, now time.Time) (MyEvents, error)

	// GetByShareToken returns the event whose share link has this token (with
	// its cover and organizers), or gorm.ErrRecordNotFound.
	GetByShareToken(ctx context.Context, token string) (*entities.Event, error)
	// SetShareToken replaces the event's share token.
	SetShareToken(ctx context.Context, eventID uuid.UUID, token string) error
	// LatestJoinRequests returns userID's newest request to each of the events.
	LatestJoinRequests(ctx context.Context, userID uuid.UUID, eventIDs []uuid.UUID) (map[uuid.UUID]entities.EventJoinRequest, error)
	// CreateJoinRequest stores a pending request. It reports false, storing
	// nothing, when the person already has one pending for the event.
	CreateJoinRequest(ctx context.Context, request *entities.EventJoinRequest) (bool, error)
	// CancelJoinRequest cancels userID's pending request and reports whether
	// there was one.
	CancelJoinRequest(ctx context.Context, eventID, userID uuid.UUID, at time.Time) (bool, error)
	// ListJoinRequests returns the pending requests, oldest first, of people
	// whose accounts are active.
	ListJoinRequests(ctx context.Context, filter JoinRequestFilter) ([]JoinRequestRow, int64, error)
	CountPendingJoinRequests(ctx context.Context, eventID uuid.UUID) (int64, error)
	// DecideJoinRequests approves or rejects pending requests of the event, in
	// the order they were made. Approving adds the person as a participant
	// with the event locked, so the quota holds; past it, requests stay
	// pending (Full).
	DecideJoinRequests(ctx context.Context, eventID uuid.UUID, requestIDs []uuid.UUID, approve bool, byUser uuid.UUID, at time.Time) (JoinDecision, error)
	// ParticipantUserIDs returns the users behind the active participants.
	ParticipantUserIDs(ctx context.Context, eventID uuid.UUID) ([]uuid.UUID, error)
	// EntityUserIDs returns the users behind an entity.
	EntityUserIDs(ctx context.Context, entityID uuid.UUID) ([]uuid.UUID, error)

	// Like records liker liking liked. A like that makes the pair mutual
	// records their match, in the same transaction. Matches stay secret until
	// the event ends (RevealMatches).
	Like(ctx context.Context, eventID, liker, liked uuid.UUID, at time.Time) (LikeResult, error)
	// Unlike removes a like, and the pair's match with it. Their chat stays:
	// chats don't depend on matches.
	Unlike(ctx context.Context, eventID, liker, liked uuid.UUID, at time.Time) (UnlikeResult, error)
	// LikedBy returns which of the given entities liker liked.
	LikedBy(ctx context.Context, eventID, liker uuid.UUID, entityIDs []uuid.UUID) (map[uuid.UUID]bool, error)
	// MatchBetween returns the pair's match and chat, if they matched.
	MatchBetween(ctx context.Context, eventID, a, b uuid.UUID) (*EventMatchRow, error)
	// Matches lists an entity's matches in the event, newest first.
	Matches(ctx context.Context, eventID, entityID uuid.UUID) ([]EventMatchRow, error)
	// RevealMatches gives every matched pair a chat (if they had none) once
	// the event has ended, and returns how many matches each entity has.
	RevealMatches(ctx context.Context, eventID uuid.UUID, at time.Time) (map[uuid.UUID]int, error)
	// MatchPairs lists the event's matches for its organizers, newest first;
	// q narrows it to pairs where either name contains it.
	MatchPairs(ctx context.Context, eventID uuid.UUID, q string, page Page) ([]EventMatchPairRow, int64, error)
	// MatchStats counts the event's matches and the participants who have one.
	MatchStats(ctx context.Context, eventID uuid.UUID) (EventMatchStats, error)

	// OpenChat returns the pair's chat, starting it if they have none. Only
	// while the event runs (Closed otherwise).
	OpenChat(ctx context.Context, eventID, a, b uuid.UUID, at time.Time) (uuid.UUID, bool, error)
	// ChatBetween is the pair's chat, if they have one.
	ChatBetween(ctx context.Context, eventID, a, b uuid.UUID) (*uuid.UUID, error)
	// Chats lists an entity's chats in the event, most recent first.
	Chats(ctx context.Context, eventID, entityID uuid.UUID) ([]EventChatRow, error)

	CreateComment(ctx context.Context, comment *entities.EventComment) error
	GetComment(ctx context.Context, id uuid.UUID) (*entities.EventComment, error)
	// ListComments returns the top-level comments on a participant's profile,
	// oldest first, each with its replies.
	ListComments(ctx context.Context, filter CommentFilter) ([]EventCommentRow, int64, error)
	// ListEventComments returns every comment of the event, newest first, for
	// moderation (deleted ones included).
	ListEventComments(ctx context.Context, eventID uuid.UUID, page Page) ([]EventCommentRow, int64, error)
	// DeleteComment deletes a comment and, for a top-level one, its replies,
	// in one transaction. It reports whether the comment was still there.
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
	// Matched: this like made a new match (kept from the participants until
	// the event ends).
	Matched bool
}

type UnlikeResult struct {
	// Closed: the event is not running (nothing was changed).
	Closed  bool
	Removed bool
	// MatchEnded: the pair had matched; the match is gone.
	MatchEnded bool
}

// EventChatRow is one of a participant's chats in an event.
type EventChatRow struct {
	EventPersonRow
	ConversationID uuid.UUID
	LastMessage    string
	LastMessageAt  *time.Time
	// Matched: the pair matched (shown only once the event has ended).
	Matched bool
}

// EventMatchPairRow is a match, for the organizers.
type EventMatchPairRow struct {
	MatchID   uuid.UUID
	MatchedAt time.Time
	A, B      EventPersonRow `gorm:"-"`
}

// EventMatchStats sums up an event's matches.
type EventMatchStats struct {
	Matches int64
	// WithMatch: participants with at least one match.
	WithMatch    int64
	Participants int64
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
	// Public: public events taking requests that the user is not in, does not
	// organize and is not invited to, soonest first.
	Public []entities.Event
}

// JoinRequestFilter narrows the pending requests an organizer sees.
type JoinRequestFilter struct {
	EventID uuid.UUID
	// Search matches the name or the username (a leading @ is fine).
	Search string
	// MinAge and MaxAge bound the age (0: no bound), on Today's date.
	MinAge, MaxAge int
	Today          time.Time
	GenderID       *uuid.UUID
	Page           Page
}

// JoinRequestRow is a pending request with who made it.
type JoinRequestRow struct {
	ID          uuid.UUID
	CreatedAt   time.Time
	Via         entities.EventJoinRequestVia
	UserID      uuid.UUID
	EntityID    uuid.UUID
	Name        string
	Username    string
	DateOfBirth *time.Time
	VerifiedAt  *time.Time
	GenderName  string
	GenderIcon  string
	Photo       *entities.Media `gorm:"-"`
}

// JoinDecision is what deciding requests did.
type JoinDecision struct {
	// Approved and Rejected are the users whose requests were decided.
	Approved, Rejected []uuid.UUID
	// Full is how many approvals were left pending: the event was full.
	Full int
}
