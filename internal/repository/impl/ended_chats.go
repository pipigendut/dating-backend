package impl

import (
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"gorm.io/gorm"
)

// EndMatchChats ends the chats of the given matches, inside tx, before the
// matches are deleted. Each chat disappears for everyone at once (its
// participants are removed, which every chat endpoint checks) and is
// soft-deleted with the two sides of its match recorded. Its messages stay for
// entities.EndedChatRetention as report evidence; the chat purge deletes them
// after that.
func EndMatchChats(tx *gorm.DB, matchIDs []uuid.UUID) error {
	if len(matchIDs) == 0 {
		return nil
	}
	var convIDs []uuid.UUID
	if err := tx.Raw(`
		UPDATE conversations c
		SET ended_entity1_id = m.entity1_id, ended_entity2_id = m.entity2_id, entity_id = NULL, deleted_at = NOW()
		FROM matches m
		WHERE m.id = c.entity_id AND m.id IN ? AND c.deleted_at IS NULL
		RETURNING c.id`, matchIDs).Scan(&convIDs).Error; err != nil {
		return err
	}
	if len(convIDs) == 0 {
		return nil
	}
	if err := tx.Where("conversation_id IN ?", convIDs).Delete(&entities.ConversationParticipant{}).Error; err != nil {
		return err
	}
	return tx.Where("conversation_id IN ?", convIDs).Delete(&entities.MessageRead{}).Error
}
