package repository

import (
	"context"

	"time"

	"github.com/google/uuid"
)

type RedisRepository interface {
	// Presence. Each WebSocket connection of a user is kept with an expiry
	// that its pings extend; the user is online while one has not expired. A
	// server that stops (crash, deploy) leaves nothing behind: its entries
	// expire on their own.
	//
	// PresenceConnect records a connection and reports whether it made the
	// user online (no other live connection).
	PresenceConnect(ctx context.Context, userID uuid.UUID, connID string, ttl time.Duration) (bool, error)
	// PresenceRefresh extends a connection (a ping came back).
	PresenceRefresh(ctx context.Context, userID uuid.UUID, connID string, ttl time.Duration) error
	// PresenceDisconnect removes a connection and reports whether the user is
	// now offline (no live connection left).
	PresenceDisconnect(ctx context.Context, userID uuid.UUID, connID string) (bool, error)
	// OnlineUsers reports, for each user, whether they have a live connection.
	OnlineUsers(ctx context.Context, userIDs []uuid.UUID) (map[uuid.UUID]bool, error)

	// Typing Indicator
	SetTyping(ctx context.Context, conversationID, userID uuid.UUID, isTyping bool) error
	IsTyping(ctx context.Context, conversationID, userID uuid.UUID) (bool, error)

	// Unread Count
	IncrementUnreadCount(ctx context.Context, userID, conversationID uuid.UUID) (int, error)
	ResetUnreadCount(ctx context.Context, userID, conversationID uuid.UUID) error
	GetUnreadCount(ctx context.Context, userID, conversationID uuid.UUID) (int, error)

	// Pub/Sub
	PublishEvent(ctx context.Context, channel string, payload interface{}) error

	// Boost
	SetUserBoost(ctx context.Context, userID uuid.UUID, expiresAt time.Time) error
	GetBoostExpiration(ctx context.Context, userID uuid.UUID) (*time.Time, error)
	DeleteUserBoost(ctx context.Context, userID uuid.UUID) error
	// Generic
	SetNX(ctx context.Context, key string, value interface{}, expiration time.Duration) (bool, error)
}
