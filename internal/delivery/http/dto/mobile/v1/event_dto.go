package dtov1

import (
	"time"

	"github.com/google/uuid"
)

// EventSummary is an event in a list.
type EventSummary struct {
	ID             uuid.UUID `json:"id"`
	Title          string    `json:"title"`
	Location       string    `json:"location"`
	CoverURL       string    `json:"cover_url,omitempty"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	Status         string    `json:"status"` // published, ongoing, ended or cancelled
	PrimaryColor   string    `json:"primary_color"`
	SecondaryColor string    `json:"secondary_color"`
}

// EventResponse is one event as the signed-in user sees it.
type EventResponse struct {
	EventSummary
	Description      string `json:"description"`
	Quota            int    `json:"quota"`
	MaxQuota         int    `json:"max_quota"`
	ParticipantCount int64  `json:"participant_count"`
	// MyRole is organizer, participant or invited.
	MyRole string `json:"my_role"`
	// InviteID is the pending invite to accept or decline, when invited.
	InviteID   *uuid.UUID       `json:"invite_id,omitempty"`
	Organizers []EventPersonDTO `json:"organizers"`
}

type EventPersonDTO struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"name"`
}

type EventInvitationDTO struct {
	InviteID  uuid.UUID    `json:"invite_id"`
	ExpiresAt time.Time    `json:"expires_at"`
	Event     EventSummary `json:"event"`
}

// MyEventsResponse is what the Events screen lists.
type MyEventsResponse struct {
	Invitations   []EventInvitationDTO `json:"invitations"`
	Participating []EventSummary       `json:"participating"`
	Organizing    []EventSummary       `json:"organizing"`
}

type EventParticipantResponse struct {
	EntityID   uuid.UUID  `json:"entity_id"`
	Type       string     `json:"type"` // user (groups later)
	UserID     *uuid.UUID `json:"user_id,omitempty"`
	Name       string     `json:"name"`
	Age        int        `json:"age"`
	PhotoURL   string     `json:"photo_url,omitempty"`
	IsVerified bool       `json:"is_verified"`
	JoinedAt   time.Time  `json:"joined_at"`
	// LikedByMe: the viewing participant liked them.
	LikedByMe bool `json:"liked_by_me"`
}

// EventInviteResponse is an invite as its organizers see it.
type EventInviteResponse struct {
	ID        uuid.UUID       `json:"id"`
	Kind      string          `json:"kind"`   // direct or link
	Status    string          `json:"status"` // pending, accepted, declined or revoked
	Expired   bool            `json:"expired"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
	Invitee   *EventPersonDTO `json:"invitee,omitempty"`
	UsedBy    *EventPersonDTO `json:"used_by,omitempty"`
}

// EventInviteLinkResponse is a new single-use link; the URL is shown once.
type EventInviteLinkResponse struct {
	InviteID  uuid.UUID `json:"invite_id"`
	URL       string    `json:"url"`
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expires_at"`
}

type EventLinkPreviewResponse struct {
	Event  EventSummary `json:"event"`
	Usable bool         `json:"usable"`
}

type EventJoinedResponse struct {
	EventID uuid.UUID `json:"event_id"`
}

// InviteByUsernameRequest: the invitee's username, as they gave it (a
// leading @ and capitals are fine).
type InviteByUsernameRequest struct {
	Username string `json:"username" binding:"required"`
}

type SetQuotaRequest struct {
	Quota int `json:"quota" binding:"required,min=1"`
}

// EventParticipantPage is one page of participants.
type EventParticipantPage struct {
	Items    []EventParticipantResponse `json:"items"`
	Page     int                        `json:"page"`
	PageSize int                        `json:"page_size"`
	Total    int64                      `json:"total"`
}

// EventInvitePage is one page of invites.
type EventInvitePage struct {
	Items    []EventInviteResponse `json:"items"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
	Total    int64                 `json:"total"`
}

// EventPersonCard is someone in an event, as lists show them.
type EventPersonCard struct {
	EntityID   uuid.UUID  `json:"entity_id"`
	UserID     *uuid.UUID `json:"user_id,omitempty"`
	Name       string     `json:"name"`
	Age        int        `json:"age"`
	PhotoURL   string     `json:"photo_url,omitempty"`
	IsVerified bool       `json:"is_verified"`
}

type EventMatchResponse struct {
	MatchID        uuid.UUID       `json:"match_id"`
	MatchedAt      time.Time       `json:"matched_at"`
	Person         EventPersonCard `json:"person"`
	ConversationID *uuid.UUID      `json:"conversation_id,omitempty"`
	LastMessage    string          `json:"last_message,omitempty"`
	LastMessageAt  *time.Time      `json:"last_message_at,omitempty"`
}

// EventProfileResponse is a participant's profile inside an event.
type EventProfileResponse struct {
	EntityID  uuid.UUID             `json:"entity_id"`
	Profile   PublicProfileResponse `json:"profile"`
	LikedByMe bool                  `json:"liked_by_me"`
	Match     *EventMatchResponse   `json:"match,omitempty"`
}

type EventLikeResponse struct {
	Matched        bool       `json:"matched"`
	ConversationID *uuid.UUID `json:"conversation_id,omitempty"`
}

type EventCommentResponse struct {
	ID        uuid.UUID              `json:"id"`
	ParentID  *uuid.UUID             `json:"parent_id,omitempty"`
	Body      string                 `json:"body"`
	CreatedAt time.Time              `json:"created_at"`
	Author    EventPersonCard        `json:"author"`
	CanDelete bool                   `json:"can_delete"`
	Replies   []EventCommentResponse `json:"replies,omitempty"`
}

type EventCommentPage struct {
	Items    []EventCommentResponse `json:"items"`
	Page     int                    `json:"page"`
	PageSize int                    `json:"page_size"`
	Total    int64                  `json:"total"`
}

type AddEventCommentRequest struct {
	Body string `json:"body" binding:"required"`
	// ParentID replies to a comment (a reply to a reply goes under the same
	// top-level comment).
	ParentID *uuid.UUID `json:"parent_id"`
}

type ReportEventCommentRequest struct {
	Reason  string `json:"reason" binding:"required"`
	Details string `json:"details"`
}

type EventResultResponse struct {
	Rank int `json:"rank"`
	// Likes is null for a place whose count the viewer may not see:
	// participants see the counts of the first places only.
	Likes  *int            `json:"likes"`
	Person EventPersonCard `json:"person"`
}

// EventResultsResponse is the frozen ranking: the top 10 and your own place
// for a participant, every place (paged) for an organizer.
type EventResultsResponse struct {
	Items    []EventResultResponse `json:"items"`
	Total    int64                 `json:"total"`
	Page     int                   `json:"page"`
	PageSize int                   `json:"page_size"`
	Mine     *EventResultResponse  `json:"mine,omitempty"`
}
