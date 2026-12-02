package services

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/repository"
	wsmsg "github.com/pipigendut/dating-backend/internal/websocket/message"
)

var presenceLogger = logging.Component("presence")

// presenceTTL is how long a connection counts as online without a ping
// coming back. Sockets are pinged about once a minute, so a connection that
// died without closing (app killed, network gone) drops off within this.
const presenceTTL = 2 * time.Minute

// Presence is what a viewer sees of someone they chat with.
type Presence struct {
	UserID       uuid.UUID
	Online       bool
	LastActiveAt time.Time
}

// PresenceService tracks who is online and shares it with the people they
// chat with. It is reciprocal: whoever hides their own activity sees no one
// else's either.
type PresenceService interface {
	// Connected, Refreshed and Disconnected follow one WebSocket connection.
	Connected(ctx context.Context, userID uuid.UUID, connID string)
	Refreshed(ctx context.Context, userID uuid.UUID, connID string)
	Disconnected(ctx context.Context, userID uuid.UUID, connID string)

	// ForConversations returns, per conversation, the presence of the other
	// person, for the ones where the viewer may see it.
	ForConversations(ctx context.Context, viewerID uuid.UUID, conversationIDs []uuid.UUID) (map[uuid.UUID]Presence, error)

	ShowActive(ctx context.Context, userID uuid.UUID) (bool, error)
	SetShowActive(ctx context.Context, userID uuid.UUID, show bool) error
}

// eventSender delivers a WebSocket event to every connection of a user, on
// any instance; the chat service implements it.
type eventSender interface {
	SendToUser(ctx context.Context, userID uuid.UUID, event wsmsg.WSEvent)
}

type presenceService struct {
	repo   repository.PresenceRepository
	online presenceStore
	events eventSender
	now    func() time.Time
}

// presenceStore is the part of the Redis repository that holds connections.
type presenceStore interface {
	PresenceConnect(ctx context.Context, userID uuid.UUID, connID string, ttl time.Duration) (bool, error)
	PresenceRefresh(ctx context.Context, userID uuid.UUID, connID string, ttl time.Duration) error
	PresenceDisconnect(ctx context.Context, userID uuid.UUID, connID string) (bool, error)
	OnlineUsers(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]bool, error)
}

func NewPresenceService(repo repository.PresenceRepository, online presenceStore, events eventSender) PresenceService {
	return &presenceService{repo: repo, online: online, events: events, now: time.Now}
}

func (s *presenceService) Connected(ctx context.Context, userID uuid.UUID, connID string) {
	first, err := s.online.PresenceConnect(ctx, userID, connID, presenceTTL)
	if err != nil {
		presenceLogger.ErrorContext(ctx, "connect failed", "user_id", userID, "error", err)
		return
	}
	now := s.now()
	if err := s.repo.Touch(ctx, userID, now); err != nil {
		presenceLogger.ErrorContext(ctx, "last active not updated", "user_id", userID, "error", err)
	}
	if first {
		s.announce(ctx, userID, wsmsg.PresencePayload{UserID: userID, Online: true, LastActiveAt: &now})
	}
}

func (s *presenceService) Refreshed(ctx context.Context, userID uuid.UUID, connID string) {
	if err := s.online.PresenceRefresh(ctx, userID, connID, presenceTTL); err != nil {
		presenceLogger.ErrorContext(ctx, "refresh failed", "user_id", userID, "error", err)
	}
}

func (s *presenceService) Disconnected(ctx context.Context, userID uuid.UUID, connID string) {
	last, err := s.online.PresenceDisconnect(ctx, userID, connID)
	if err != nil {
		presenceLogger.ErrorContext(ctx, "disconnect failed", "user_id", userID, "error", err)
		return
	}
	if !last {
		return
	}
	now := s.now()
	if err := s.repo.Touch(ctx, userID, now); err != nil {
		presenceLogger.ErrorContext(ctx, "last active not updated", "user_id", userID, "error", err)
	}
	s.announce(ctx, userID, wsmsg.PresencePayload{UserID: userID, Online: false, LastActiveAt: &now})
}

// announce tells the people userID chats with about them, unless userID
// hides their activity.
func (s *presenceService) announce(ctx context.Context, userID uuid.UUID, payload wsmsg.PresencePayload) {
	show, err := s.repo.ShowActive(ctx, userID)
	if err != nil {
		presenceLogger.ErrorContext(ctx, "show active not loaded", "user_id", userID, "error", err)
		return
	}
	if show {
		s.tellWatchers(ctx, userID, payload)
	}
}

func (s *presenceService) tellWatchers(ctx context.Context, userID uuid.UUID, payload wsmsg.PresencePayload) {
	watchers, err := s.repo.Watchers(ctx, userID)
	if err != nil {
		presenceLogger.ErrorContext(ctx, "watchers not loaded", "user_id", userID, "error", err)
		return
	}
	for _, w := range watchers {
		s.events.SendToUser(ctx, w, wsmsg.WSEvent{Type: wsmsg.EventPresence, Payload: payload})
	}
}

func (s *presenceService) ForConversations(ctx context.Context, viewerID uuid.UUID, conversationIDs []uuid.UUID) (map[uuid.UUID]Presence, error) {
	rows, err := s.repo.Visible(ctx, viewerID, conversationIDs)
	if err != nil {
		return nil, err
	}
	users := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		users[i] = row.UserID
	}
	online, err := s.online.OnlineUsers(ctx, users)
	if err != nil {
		return nil, err
	}
	out := make(map[uuid.UUID]Presence, len(rows))
	for _, row := range rows {
		out[row.ConversationID] = Presence{UserID: row.UserID, Online: online[row.UserID], LastActiveAt: row.LastActiveAt}
	}
	return out, nil
}

func (s *presenceService) ShowActive(ctx context.Context, userID uuid.UUID) (bool, error) {
	return s.repo.ShowActive(ctx, userID)
}

// SetShowActive switches whether the user shares their activity, and tells
// the people they chat with at once: their current state, or that it is
// hidden now.
func (s *presenceService) SetShowActive(ctx context.Context, userID uuid.UUID, show bool) error {
	if err := s.repo.SetShowActive(ctx, userID, show); err != nil {
		return err
	}
	payload := wsmsg.PresencePayload{UserID: userID}
	if show {
		online, err := s.online.OnlineUsers(ctx, []uuid.UUID{userID})
		if err != nil {
			return err
		}
		at, err := s.repo.LastActive(ctx, userID)
		if err != nil {
			return err
		}
		payload.Online, payload.LastActiveAt = online[userID], &at
	}
	s.tellWatchers(ctx, userID, payload)
	return nil
}
