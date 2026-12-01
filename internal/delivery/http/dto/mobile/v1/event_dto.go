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
	City           string    `json:"city,omitempty"`
	Quota          int       `json:"quota"`
	CoverURL       string    `json:"cover_url,omitempty"`
	StartsAt       time.Time `json:"starts_at"`
	EndsAt         time.Time `json:"ends_at"`
	Status         string    `json:"status"`     // published, ongoing, ended or cancelled
	Visibility     string    `json:"visibility"` // public or private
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
	// MyRole is organizer, participant, invited, or visitor (not in it: a
	// public event, or a private one opened from its share link).
	MyRole string `json:"my_role"`
	// InviteID is the pending invite to accept or decline, when invited.
	InviteID *uuid.UUID `json:"invite_id,omitempty"`
	// MyRequest is a visitor's request to join, when pending or rejected
	// within the cooldown; absent when they can request.
	MyRequest *JoinRequestStateDTO `json:"my_request,omitempty"`
	// PendingRequests is how many requests wait for an answer (organizers).
	PendingRequests int64            `json:"pending_requests"`
	Organizers      []EventPersonDTO `json:"organizers"`
}

// JoinRequestStateDTO is where the user's request to join stands.
type JoinRequestStateDTO struct {
	Status string `json:"status"` // pending or rejected
	// RetryAt is when a rejected person can ask again.
	RetryAt *time.Time `json:"retry_at,omitempty"`
}

type EventPersonDTO struct {
	UserID uuid.UUID `json:"user_id"`
	Name   string    `json:"name"`
}

// EventListItem is an event's card under Events.
type EventListItem struct {
	Event            EventSummary `json:"event"`
	ParticipantCount int          `json:"participant_count"`
	// Organizer: you organize it (Your events).
	Organizer bool `json:"organizer"`
	// InviteID: your pending invitation to it (Invitations): accept or decline.
	InviteID        *uuid.UUID `json:"invite_id,omitempty"`
	InviteExpiresAt *time.Time `json:"invite_expires_at,omitempty"`
	// MyRequest: your request to join it (Public events), when you made one.
	MyRequest *JoinRequestStateDTO `json:"my_request,omitempty"`
}

// EventListPage is a page of one section of Events.
type EventListPage struct {
	Items    []EventListItem `json:"items"`
	Page     int             `json:"page"`
	PageSize int             `json:"page_size"`
	Total    int64           `json:"total"`
}

// EventsOverviewResponse is the Events screen: the first few events of each
// section and how many there are (each event in one section only).
type EventsOverviewResponse struct {
	Mine        EventListPage `json:"mine"`
	Invitations EventListPage `json:"invitations"`
	Public      EventListPage `json:"public"`
	// PastTotal: your ended and cancelled events (section past).
	PastTotal int64 `json:"past_total"`
}

// EventInviteCodeResponse is an event's invite code, as XXXX-XXXX.
type EventInviteCodeResponse struct {
	Code string `json:"code"`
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
	Status    string          `json:"status"` // pending, accepted, declined or revoked
	Expired   bool            `json:"expired"`
	CreatedAt time.Time       `json:"created_at"`
	ExpiresAt time.Time       `json:"expires_at"`
	Invitee   *EventPersonDTO `json:"invitee,omitempty"`
}

// EventShareLinkResponse is the event's share link: whoever opens it can
// request to join.
type EventShareLinkResponse struct {
	URL string `json:"url"`
}

// JoinRequestItem is a pending request, as organizers see it.
type JoinRequestItem struct {
	ID        uuid.UUID `json:"id"`
	CreatedAt time.Time `json:"created_at"`
	Via       string    `json:"via"` // list (a public event) or link (the share link)
	UserID    uuid.UUID `json:"user_id"`
	EntityID  uuid.UUID `json:"entity_id"`
	Name      string    `json:"name"`
	// Username: organizers see requesters' usernames, to know who asks.
	Username   string              `json:"username"`
	Age        int                 `json:"age"`
	Gender     *MasterItemResponse `json:"gender,omitempty"`
	PhotoURL   string              `json:"photo_url,omitempty"`
	IsVerified bool                `json:"is_verified"`
}

// JoinRequestPage is one page of pending requests.
type JoinRequestPage struct {
	Items    []JoinRequestItem `json:"items"`
	Page     int               `json:"page"`
	PageSize int               `json:"page_size"`
	Total    int64             `json:"total"`
}

// DecideRequestsRequest approves or rejects requests.
type DecideRequestsRequest struct {
	RequestIDs []uuid.UUID `json:"request_ids" binding:"required,min=1,max=100"`
	Approve    *bool       `json:"approve" binding:"required"`
}

// DecideRequestsResponse is what was decided; Full approvals stay pending
// (the event is full).
type DecideRequestsResponse struct {
	Approved int `json:"approved"`
	Rejected int `json:"rejected"`
	Full     int `json:"full"`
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
	// ConversationID is your chat with them, if you have one.
	ConversationID *uuid.UUID `json:"conversation_id,omitempty"`
	// Match: you matched. Set only once the event has ended.
	Match *EventMatchResponse `json:"match,omitempty"`
}

// EventChatResponse is one of your chats in an event.
type EventChatResponse struct {
	ConversationID uuid.UUID       `json:"conversation_id"`
	Person         EventPersonCard `json:"person"`
	LastMessage    string          `json:"last_message,omitempty"`
	LastMessageAt  *time.Time      `json:"last_message_at,omitempty"`
	// Matched: you matched (only once the event has ended).
	Matched bool `json:"matched"`
	// Open: you can send messages (the event runs, or it ended and you matched).
	Open bool `json:"open"`
}

type OpenEventChatResponse struct {
	ConversationID uuid.UUID `json:"conversation_id"`
}

// EventMatchPair is a match, for the organizers.
type EventMatchPair struct {
	MatchID   uuid.UUID       `json:"match_id"`
	MatchedAt time.Time       `json:"matched_at"`
	A         EventPersonCard `json:"a"`
	B         EventPersonCard `json:"b"`
}

// EventMatchPairPage is a page of an event's matches, with totals.
type EventMatchPairPage struct {
	Items    []EventMatchPair `json:"items"`
	Page     int              `json:"page"`
	PageSize int              `json:"page_size"`
	Total    int64            `json:"total"`
	// Matches in the whole event; WithMatch: participants with at least one.
	Matches      int64 `json:"matches"`
	WithMatch    int64 `json:"with_match"`
	Participants int64 `json:"participants"`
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
