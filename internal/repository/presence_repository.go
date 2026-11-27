package repository

import (
	"context"
	"time"

	"github.com/google/uuid"
)

// PresenceActivity is what a user's partner in a chat may see of them.
type PresenceActivity struct {
	ConversationID uuid.UUID
	UserID         uuid.UUID
	LastActiveAt   time.Time
}

// PresenceRepository answers who may see whose activity. Activity is shared
// only in direct chats that no block locks, and only between two people who
// both show it.
type PresenceRepository interface {
	// ShowActive reports whether the user shows their activity.
	ShowActive(ctx context.Context, userID uuid.UUID) (bool, error)
	SetShowActive(ctx context.Context, userID uuid.UUID, show bool) error
	// Touch records that the user was active at `at`.
	Touch(ctx context.Context, userID uuid.UUID, at time.Time) error
	// LastActive is when the user was last active.
	LastActive(ctx context.Context, userID uuid.UUID) (time.Time, error)
	// Watchers are the users who chat with userID and show their own
	// activity: the people told when userID comes and goes.
	Watchers(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error)
	// Visible returns, for each of the viewer's conversations listed, the
	// other person whose activity the viewer may see. Conversations without
	// one are left out, as is everything when the viewer hides their own.
	Visible(ctx context.Context, viewerID uuid.UUID, conversationIDs []uuid.UUID) ([]PresenceActivity, error)
}
