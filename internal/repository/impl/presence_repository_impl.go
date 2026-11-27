package impl

import (
	"context"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
)

type presenceRepository struct {
	db *gorm.DB
}

func NewPresenceRepository(db *gorm.DB) repository.PresenceRepository {
	return &presenceRepository{db: db}
}

func (r *presenceRepository) ShowActive(ctx context.Context, userID uuid.UUID) (bool, error) {
	var show bool
	err := r.db.WithContext(ctx).Model(&entities.User{}).Where("id = ?", userID).Select("show_active").Scan(&show).Error
	return show, err
}

func (r *presenceRepository) SetShowActive(ctx context.Context, userID uuid.UUID, show bool) error {
	// UpdateColumn: a privacy switch is not a profile edit, so updated_at stays.
	return r.db.WithContext(ctx).Model(&entities.User{}).Where("id = ?", userID).UpdateColumn("show_active", show).Error
}

func (r *presenceRepository) Touch(ctx context.Context, userID uuid.UUID, at time.Time) error {
	return r.db.WithContext(ctx).Model(&entities.User{}).Where("id = ?", userID).UpdateColumn("last_active_at", at).Error
}

func (r *presenceRepository) LastActive(ctx context.Context, userID uuid.UUID) (time.Time, error) {
	var at time.Time
	err := r.db.WithContext(ctx).Model(&entities.User{}).Where("id = ?", userID).Select("last_active_at").Scan(&at).Error
	return at, err
}

// sharedActivity joins a user (me) to the people they chat with (them) where
// activity may be shared: a direct chat, not deleted, not locked by a block,
// and the other person is a live account that shows their own.
const sharedActivity = `
	FROM conversations c
	JOIN matches m ON m.id = c.entity_id
	JOIN conversation_participants mine ON mine.conversation_id = c.id AND mine.user_id = @me
	JOIN conversation_participants theirs ON theirs.conversation_id = c.id AND theirs.user_id <> @me
	JOIN users them ON them.id = theirs.user_id AND them.deleted_at IS NULL AND them.show_active
	WHERE c.type = 'direct' AND c.deleted_at IS NULL
	  AND NOT entities_blocked(m.entity1_id, m.entity2_id)`

func (r *presenceRepository) Watchers(ctx context.Context, userID uuid.UUID) ([]uuid.UUID, error) {
	ids := []uuid.UUID{}
	err := r.db.WithContext(ctx).Raw(`SELECT DISTINCT them.id`+sharedActivity,
		map[string]any{"me": userID}).Scan(&ids).Error
	return ids, err
}

func (r *presenceRepository) Visible(ctx context.Context, viewerID uuid.UUID, conversationIDs []uuid.UUID) ([]repository.PresenceActivity, error) {
	out := []repository.PresenceActivity{}
	if len(conversationIDs) == 0 {
		return out, nil
	}
	err := r.db.WithContext(ctx).Raw(`
		SELECT c.id AS conversation_id, them.id AS user_id, them.last_active_at`+sharedActivity+`
		  AND c.id IN @conversations
		  AND EXISTS (SELECT 1 FROM users me WHERE me.id = @me AND me.show_active)`,
		map[string]any{"me": viewerID, "conversations": conversationIDs}).Scan(&out).Error
	return out, err
}
