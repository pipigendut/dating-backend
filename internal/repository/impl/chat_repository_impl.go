package impl

import (
	"context"
	"database/sql"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type chatRepository struct {
	db *gorm.DB
}

func NewChatRepository(db *gorm.DB) repository.ChatRepository {
	return &chatRepository{db: db}
}

func (r *chatRepository) BlockStatus(ctx context.Context, userID uuid.UUID, conversationIDs []uuid.UUID) (map[uuid.UUID]entities.ConversationBlock, error) {
	out := make(map[uuid.UUID]entities.ConversationBlock, len(conversationIDs))
	if len(conversationIDs) == 0 {
		return out, nil
	}
	var rows []struct {
		ID      uuid.UUID
		Blocked bool
		ByMe    bool
	}
	err := r.db.WithContext(ctx).Raw(`
		SELECT c.id,
		       entities_blocked(m.entity1_id, m.entity2_id) AS blocked,
		       EXISTS (SELECT 1 FROM user_blocks ub
		               WHERE ub.blocker_user_id = ? AND ub.blocked_entity_id IN (m.entity1_id, m.entity2_id)) AS by_me
		FROM conversations c
		JOIN matches m ON m.id = c.entity_id
		WHERE c.id IN ?`, userID, conversationIDs).Scan(&rows).Error
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.ID] = entities.ConversationBlock{Blocked: row.Blocked, ByMe: row.Blocked && row.ByMe}
	}
	return out, nil
}

func (r *chatRepository) ConversationsAffectedByBlock(ctx context.Context, userID, entityID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.db.WithContext(ctx).Raw(`
		WITH mine AS (
			SELECT u.entity_id AS id FROM users u WHERE u.id = @user
			UNION
			SELECT g.entity_id FROM groups g JOIN group_members gm ON gm.group_id = g.id WHERE gm.user_id = @user
		), theirs AS (
			SELECT CAST(@entity AS uuid) AS id
			UNION
			SELECT g.entity_id FROM groups g
			JOIN group_members gm ON gm.group_id = g.id
			JOIN users u ON u.id = gm.user_id
			WHERE u.entity_id = @entity
		)
		SELECT c.id
		FROM conversations c
		JOIN matches m ON m.id = c.entity_id
		WHERE c.deleted_at IS NULL
		  AND ((m.entity1_id IN (SELECT id FROM mine) AND m.entity2_id IN (SELECT id FROM theirs))
		    OR (m.entity2_id IN (SELECT id FROM mine) AND m.entity1_id IN (SELECT id FROM theirs)))`,
		sql.Named("user", userID), sql.Named("entity", entityID)).Scan(&ids).Error
	return ids, err
}

func (r *chatRepository) CreateConversation(ctx context.Context, conversation *entities.Conversation) error {
	return r.db.WithContext(ctx).Create(conversation).Error
}

func (r *chatRepository) GetNewMatches(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error) {
	var convs []entities.Conversation
	query := r.db.WithContext(ctx).
		Preload("Participants", "user_id != ?", userID).
		Preload("Participants.User.Photos").Preload("Participants.User.Photos.Media").
		Preload("Participants.Presence").
		Preload("Match").
		Preload("Match.Entity1.User").
		Preload("Match.Entity1.Group.Members").
		Preload("Match.Entity1.Group").
		Preload("Match.Entity2.User").
		Preload("Match.Entity2.Group.Members").
		Preload("Match.Entity2.Group").
		Table("conversations").
		Select("conversations.*").
		Joins("JOIN conversation_participants cp ON cp.conversation_id = conversations.id").
		Where("cp.user_id = ? AND conversations.last_message_id IS NULL AND conversations.visible_at <= ?", userID, time.Now()).
		// Event chats live inside their event, not in the app's lists.
		Where("conversations.type <> ?", entities.ConversationTypeEvent).
		Order("conversations.created_at DESC").
		Limit(limit)

	if cursor != nil {
		query = query.Where("conversations.created_at < ?", cursor)
	}

	err := query.Find(&convs).Error

	return convs, err
}

func (r *chatRepository) GetConversationByID(ctx context.Context, id uuid.UUID) (*entities.Conversation, error) {
	var conv entities.Conversation
	err := r.db.WithContext(ctx).
		Preload("Participants.User.Photos").Preload("Participants.User.Photos.Media").
		Preload("Participants.Presence").
		Preload("Match").
		Preload("Match.Entity1.User").
		Preload("Match.Entity1.Group.Members").
		Preload("Match.Entity1.Group").
		Preload("Match.Entity2.User").
		Preload("Match.Entity2.Group.Members").
		Preload("Match.Entity2.Group").
		Where("id = ?", id).
		First(&conv).Error

	if err != nil {
		return nil, err
	}

	// Fetch last message separately to avoid the Limit(1) bug on Preload
	var lastMsg entities.Message
	if err := r.db.WithContext(ctx).
		Preload("Sender.Photos").Preload("Sender.Photos.Media").
		Preload("Media").
		Where("conversation_id = ?", conv.ID).
		Order("created_at DESC").
		First(&lastMsg).Error; err == nil {
		conv.Messages = []entities.Message{lastMsg}
	}

	return &conv, nil
}

func (r *chatRepository) GetUserConversations(ctx context.Context, userID uuid.UUID, limit int, cursor *time.Time) ([]entities.Conversation, error) {
	var convs []entities.Conversation
	query := r.db.WithContext(ctx).
		Preload("Participants", "user_id != ?", userID).
		Preload("Participants.User.Photos").Preload("Participants.User.Photos.Media").
		Preload("Participants.Presence").
		Preload("Match").
		Preload("Match.Entity1.User").
		Preload("Match.Entity1.Group.Members").
		Preload("Match.Entity1.Group").
		Preload("Match.Entity2.User").
		Preload("Match.Entity2.Group.Members").
		Preload("Match.Entity2.Group").
		Table("conversations").
		Select("conversations.*").
		Joins("JOIN conversation_participants cp ON cp.conversation_id = conversations.id").
		Where("cp.user_id = ? AND conversations.last_message_id IS NOT NULL AND conversations.visible_at <= ?", userID, time.Now()).
		Where("conversations.type <> ?", entities.ConversationTypeEvent).
		Order("conversations.last_message_at DESC").
		Limit(limit)

	if cursor != nil && !cursor.IsZero() {
		query = query.Where("conversations.last_message_at < ?", cursor)
	}

	err := query.Find(&convs).Error
	if err != nil {
		return nil, err
	}

	for i := range convs {
		var lastMsg entities.Message
		if err := r.db.WithContext(ctx).
			Preload("Sender.Photos").Preload("Sender.Photos.Media").
			Preload("Media").
			Where("conversation_id = ?", convs[i].ID).
			Order("created_at DESC").
			First(&lastMsg).Error; err == nil {
			convs[i].Messages = []entities.Message{lastMsg}
		}
	}

	return convs, nil
}

func (r *chatRepository) GetConversationBetweenUsers(ctx context.Context, user1ID, user2ID uuid.UUID) (*entities.Conversation, error) {
	var conv entities.Conversation
	err := r.db.WithContext(ctx).
		Raw(`
			SELECT c.* FROM conversations c
			JOIN conversation_participants cp1 ON c.id = cp1.conversation_id
			JOIN conversation_participants cp2 ON c.id = cp2.conversation_id
			WHERE cp1.user_id = ? AND cp2.user_id = ? AND c.type = 'direct'
		`, user1ID, user2ID).
		First(&conv).Error
	if err != nil {
		return nil, err
	}
	return &conv, nil
}

func (r *chatRepository) GetConversationByEntityID(ctx context.Context, entityID uuid.UUID) (*entities.Conversation, error) {
	var conv entities.Conversation
	err := r.db.WithContext(ctx).Where("entity_id = ?", entityID).First(&conv).Error
	if err != nil {
		return nil, err
	}
	return &conv, nil
}

func (r *chatRepository) GetUnreadCount(ctx context.Context, conversationID, userID uuid.UUID) (int, error) {
	var count int64
	err := r.db.WithContext(ctx).Table("messages m").
		Joins("JOIN conversation_participants cp ON cp.conversation_id = m.conversation_id").
		Where("cp.conversation_id = ? AND cp.user_id = ?", conversationID, userID).
		Where("m.sender_id != ?", userID).
		Where("m.created_at > (SELECT COALESCE(ms.created_at, '1970-01-01') FROM messages ms WHERE ms.id = cp.last_read_message_id)").
		Count(&count).Error
	return int(count), err
}

func (r *chatRepository) IsParticipant(ctx context.Context, conversationID, userID uuid.UUID) (bool, error) {
	var count int64
	err := r.db.WithContext(ctx).Model(&entities.ConversationParticipant{}).
		Where("conversation_id = ? AND user_id = ?", conversationID, userID).
		Count(&count).Error
	return count > 0, err
}

func (r *chatRepository) GetParticipantIDs(ctx context.Context, conversationID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.db.WithContext(ctx).Model(&entities.ConversationParticipant{}).
		Where("conversation_id = ?", conversationID).
		Pluck("user_id", &ids).Error
	return ids, err
}

func (r *chatRepository) CreateMessage(ctx context.Context, message *entities.Message) error {
	return r.db.WithContext(ctx).Create(message).Error
}

func (r *chatRepository) GetConversationMessages(ctx context.Context, conversationID uuid.UUID, limit int, offset int) ([]entities.Message, error) {
	var msgs []entities.Message
	err := r.db.WithContext(ctx).
		Preload("Sender.Photos").Preload("Sender.Photos.Media").
		Preload("Media").
		Where("conversation_id = ?", conversationID).
		Order("created_at DESC").
		Limit(limit).
		Offset(offset).
		Find(&msgs).Error
	return msgs, err
}

func (r *chatRepository) MarkMessagesAsRead(ctx context.Context, conversationID, userID uuid.UUID, messageID uuid.UUID) error {
	err := r.db.WithContext(ctx).Model(&entities.ConversationParticipant{}).
		Where("conversation_id = ? AND user_id = ?", conversationID, userID).
		Update("last_read_message_id", messageID).Error
	if err != nil {
		return err
	}

	read := entities.MessageRead{
		MessageID:      messageID,
		UserID:         userID,
		ConversationID: conversationID,
	}
	return r.db.WithContext(ctx).Create(&read).Error
}

func (r *chatRepository) UpdateConversationLastMessage(ctx context.Context, conversationID, messageID uuid.UUID, sentAt time.Time) error {
	return r.db.WithContext(ctx).Model(&entities.Conversation{}).
		Where("id = ?", conversationID).
		Updates(map[string]interface{}{
			"last_message_id": messageID,
			"last_message_at": sentAt,
		}).Error
}

func (r *chatRepository) UpdatePresence(ctx context.Context, presence *entities.UserPresence) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "user_id"}},
		DoUpdates: clause.AssignmentColumns([]string{"is_online", "last_seen_at", "updated_at"}),
	}).Create(presence).Error
}

func (r *chatRepository) GetUserPresence(ctx context.Context, userID uuid.UUID) (*entities.UserPresence, error) {
	var presence entities.UserPresence
	err := r.db.WithContext(ctx).Where("user_id = ?", userID).First(&presence).Error
	if err != nil {
		return nil, err
	}
	return &presence, nil
}

func (r *chatRepository) PurgeEndedConversations(ctx context.Context, endedBefore time.Time, limit int) (int64, error) {
	// Messages, participants and read receipts go with the conversation (ON
	// DELETE CASCADE); a report keeps its own copy of the evidence.
	res := r.db.WithContext(ctx).Exec(`
		DELETE FROM conversations WHERE id IN (
			SELECT id FROM conversations
			WHERE deleted_at IS NOT NULL AND deleted_at < ?
			ORDER BY deleted_at
			LIMIT ?
		)`, endedBefore, limit)
	return res.RowsAffected, res.Error
}

func (r *chatRepository) PurgeDeletedMessages(ctx context.Context, deletedBefore time.Time, limit int) (int64, error) {
	res := r.db.WithContext(ctx).Exec(`
		DELETE FROM messages WHERE id IN (
			SELECT id FROM messages
			WHERE deleted_at IS NOT NULL AND deleted_at < ?
			ORDER BY deleted_at
			LIMIT ?
		)`, deletedBefore, limit)
	return res.RowsAffected, res.Error
}

func (r *chatRepository) EventChatState(ctx context.Context, conversationID, senderID uuid.UUID) (repository.EventChatState, error) {
	var st repository.EventChatState
	err := r.db.WithContext(ctx).Raw(`
		SELECT c.type = 'event' AS is_event,
		       COALESCE(e.status = 'ongoing', false) AS ongoing,
		       EXISTS (SELECT 1 FROM event_participants p JOIN users u ON u.entity_id = p.entity_id
		               WHERE p.event_id = c.event_id AND u.id = @sender AND p.removed_at IS NULL) AS sender_in,
		       COALESCE((SELECT entities_blocked(m.entity1_id, m.entity2_id) FROM event_matches m WHERE m.id = c.event_match_id), false) AS blocked
		FROM conversations c
		LEFT JOIN events e ON e.id = c.event_id
		WHERE c.id = @conv`, sql.Named("conv", conversationID), sql.Named("sender", senderID)).Scan(&st).Error
	return st, err
}
