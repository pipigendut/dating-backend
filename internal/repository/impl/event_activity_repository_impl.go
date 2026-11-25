package impl

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// What participants do in an event: likes, matches and their chats,
// comments, and the frozen ranking.

// lockOngoing locks the event row for the transaction (shared) and reports
// whether the event is running. Ending an event updates that row, so a like
// either lands before the ranking is frozen or sees the event ended.
func lockOngoing(tx *gorm.DB, eventID uuid.UUID) (bool, error) {
	var status string
	err := tx.Raw("SELECT status FROM events WHERE id = ? FOR SHARE", eventID).Scan(&status).Error
	return status == string(entities.EventStatusOngoing), err
}

// orderedPair returns a and b with the smaller first, as event_matches keeps them.
func orderedPair(a, b uuid.UUID) (uuid.UUID, uuid.UUID) {
	if a.String() < b.String() {
		return a, b
	}
	return b, a
}

// attachPhotos fills in the main photo of each person that is a user.
func attachPhotos(db *gorm.DB, people []*repository.EventPersonRow) error {
	var userIDs []uuid.UUID
	for _, p := range people {
		if p.UserID != nil {
			userIDs = append(userIDs, *p.UserID)
		}
	}
	if len(userIDs) == 0 {
		return nil
	}
	var photos []entities.Photo
	if err := db.Preload("Media").Where("user_id IN ? AND is_main", userIDs).Find(&photos).Error; err != nil {
		return err
	}
	byUser := map[uuid.UUID]*entities.Media{}
	for i := range photos {
		byUser[photos[i].UserID] = photos[i].Media
	}
	for _, p := range people {
		if p.UserID != nil {
			p.Photo = byUser[*p.UserID]
		}
	}
	return nil
}

// freezeResults stores the ranking of an event that just ended: likes from
// participants still in the event, to participants still in it (banned and
// deleted accounts are left out). Ties go to whoever reached their count
// first; someone with no likes counts from when they joined.
func freezeResults(tx *gorm.DB, eventID uuid.UUID) error {
	return tx.Exec(`
		INSERT INTO event_results (event_id, entity_id, likes, rank, reached_at)
		SELECT @event, p.entity_id, COALESCE(l.likes, 0),
		       ROW_NUMBER() OVER (ORDER BY COALESCE(l.likes, 0) DESC, COALESCE(l.reached_at, p.joined_at), p.entity_id),
		       COALESCE(l.reached_at, p.joined_at)
		FROM event_participants p
		LEFT JOIN users u ON u.entity_id = p.entity_id
		LEFT JOIN (
			SELECT el.liked_entity_id, count(*) AS likes, max(el.created_at) AS reached_at
			FROM event_likes el
			JOIN event_participants lp ON lp.event_id = el.event_id AND lp.entity_id = el.liker_entity_id AND lp.removed_at IS NULL
			WHERE el.event_id = @event
			GROUP BY el.liked_entity_id
		) l ON l.liked_entity_id = p.entity_id
		WHERE p.event_id = @event AND p.removed_at IS NULL
		  AND (u.id IS NULL OR (u.deleted_at IS NULL AND u.status <> 'banned'))
		ON CONFLICT DO NOTHING`, sql.Named("event", eventID)).Error
}

func (r *eventRepository) ParticipantUserIDs(ctx context.Context, eventID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.db.WithContext(ctx).Raw(`
		SELECT DISTINCT x.user_id
		FROM event_participants p, LATERAL entity_user_ids(p.entity_id) x
		WHERE p.event_id = ? AND p.removed_at IS NULL`, eventID).Scan(&ids).Error
	return ids, err
}

func (r *eventRepository) EntityUserIDs(ctx context.Context, entityID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.db.WithContext(ctx).Raw("SELECT user_id FROM entity_user_ids(?)", entityID).Scan(&ids).Error
	return ids, err
}

func (r *eventRepository) Like(ctx context.Context, eventID, liker, liked uuid.UUID, at time.Time) (repository.LikeResult, error) {
	var out repository.LikeResult
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		open, err := lockOngoing(tx, eventID)
		if err != nil || !open {
			out.Closed = !open
			return err
		}
		res := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&entities.EventLike{
			EventID: eventID, LikerEntityID: liker, LikedEntityID: liked, CreatedAt: at,
		})
		if res.Error != nil {
			return res.Error
		}
		out.Created = res.RowsAffected > 0
		if !out.Created {
			return nil
		}
		var mutual int64
		if err := tx.Model(&entities.EventLike{}).
			Where("event_id = ? AND liker_entity_id = ? AND liked_entity_id = ?", eventID, liked, liker).
			Count(&mutual).Error; err != nil {
			return err
		}
		if mutual == 0 {
			return nil
		}

		e1, e2 := orderedPair(liker, liked)
		match := &entities.EventMatch{ID: uuid.New(), CreatedAt: at, EventID: eventID, Entity1ID: e1, Entity2ID: e2}
		res = tx.Clauses(clause.OnConflict{DoNothing: true}).Create(match)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return nil // matched already (both liked at the same time)
		}

		// The match's chat, with the users behind both sides.
		var userIDs []uuid.UUID
		if err := tx.Raw("SELECT user_id FROM entity_user_ids(?) UNION SELECT user_id FROM entity_user_ids(?)", e1, e2).
			Scan(&userIDs).Error; err != nil {
			return err
		}
		conv := &entities.Conversation{
			Type: entities.ConversationTypeEvent, EventID: &eventID, EventMatchID: &match.ID,
			LastMessageAt: at, VisibleAt: at,
		}
		conv.ID = uuid.New()
		if err := tx.Omit(clause.Associations).Create(conv).Error; err != nil {
			return err
		}
		for _, uid := range userIDs {
			p := &entities.ConversationParticipant{ConversationID: conv.ID, UserID: uid}
			p.ID = uuid.New()
			if err := tx.Omit(clause.Associations).Create(p).Error; err != nil {
				return err
			}
		}
		out.Match, out.ConversationID = match, conv.ID
		return nil
	})
	return out, err
}

func (r *eventRepository) Unlike(ctx context.Context, eventID, liker, liked uuid.UUID, at time.Time) (repository.UnlikeResult, error) {
	var out repository.UnlikeResult
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		open, err := lockOngoing(tx, eventID)
		if err != nil || !open {
			out.Closed = !open
			return err
		}
		res := tx.Where("event_id = ? AND liker_entity_id = ? AND liked_entity_id = ?", eventID, liker, liked).Delete(&entities.EventLike{})
		if res.Error != nil {
			return res.Error
		}
		out.Removed = res.RowsAffected > 0
		if !out.Removed {
			return nil
		}
		e1, e2 := orderedPair(liker, liked)
		var match entities.EventMatch
		err = tx.Where("event_id = ? AND entity1_id = ? AND entity2_id = ?", eventID, e1, e2).First(&match).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		// End the chat like an unmatch: gone for both, messages kept for
		// EndedChatRetention as report evidence.
		var convIDs []uuid.UUID
		if err := tx.Raw(`
			UPDATE conversations
			SET ended_entity1_id = @e1, ended_entity2_id = @e2, event_match_id = NULL, deleted_at = @at
			WHERE event_match_id = @match AND deleted_at IS NULL
			RETURNING id`, sql.Named("e1", e1), sql.Named("e2", e2), sql.Named("at", at), sql.Named("match", match.ID)).
			Scan(&convIDs).Error; err != nil {
			return err
		}
		if len(convIDs) > 0 {
			if err := tx.Where("conversation_id IN ?", convIDs).Delete(&entities.ConversationParticipant{}).Error; err != nil {
				return err
			}
			if err := tx.Where("conversation_id IN ?", convIDs).Delete(&entities.MessageRead{}).Error; err != nil {
				return err
			}
			out.ConversationID = convIDs[0]
		}
		if err := tx.Delete(&match).Error; err != nil {
			return err
		}
		out.MatchEnded = true
		return nil
	})
	return out, err
}

func (r *eventRepository) LikedBy(ctx context.Context, eventID, liker uuid.UUID, entityIDs []uuid.UUID) (map[uuid.UUID]bool, error) {
	out := map[uuid.UUID]bool{}
	if len(entityIDs) == 0 {
		return out, nil
	}
	var liked []uuid.UUID
	err := r.db.WithContext(ctx).Model(&entities.EventLike{}).
		Where("event_id = ? AND liker_entity_id = ? AND liked_entity_id IN ?", eventID, liker, entityIDs).
		Pluck("liked_entity_id", &liked).Error
	for _, id := range liked {
		out[id] = true
	}
	return out, err
}

const matchRowSelect = `
	SELECT m.id AS match_id, m.created_at AS matched_at,
	       other.id AS entity_id, u.id AS user_id, COALESCE(u.full_name, '') AS name,
	       COALESCE(u.age, 0) AS age, u.verified_at,
	       c.id AS conversation_id, COALESCE(lm.content, '') AS last_message, lm.created_at AS last_message_at
	FROM event_matches m
	JOIN entities other ON other.id = CASE WHEN m.entity1_id = @me THEN m.entity2_id ELSE m.entity1_id END
	LEFT JOIN users u ON u.entity_id = other.id
	LEFT JOIN conversations c ON c.event_match_id = m.id AND c.deleted_at IS NULL
	LEFT JOIN messages lm ON lm.id = c.last_message_id`

func (r *eventRepository) MatchBetween(ctx context.Context, eventID, a, b uuid.UUID) (*repository.EventMatchRow, error) {
	e1, e2 := orderedPair(a, b)
	var rows []repository.EventMatchRow
	err := r.db.WithContext(ctx).Raw(matchRowSelect+` WHERE m.event_id = @event AND m.entity1_id = @e1 AND m.entity2_id = @e2`,
		sql.Named("me", a), sql.Named("event", eventID), sql.Named("e1", e1), sql.Named("e2", e2)).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return &rows[0], nil
}

func (r *eventRepository) Matches(ctx context.Context, eventID, entityID uuid.UUID) ([]repository.EventMatchRow, error) {
	db := r.db.WithContext(ctx)
	var rows []repository.EventMatchRow
	err := db.Raw(matchRowSelect+`
		WHERE m.event_id = @event AND (m.entity1_id = @me OR m.entity2_id = @me)
		  AND (u.id IS NULL OR (u.deleted_at IS NULL AND u.status <> 'banned'))
		ORDER BY COALESCE(lm.created_at, m.created_at) DESC`,
		sql.Named("me", entityID), sql.Named("event", eventID)).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return rows, err
	}
	people := make([]*repository.EventPersonRow, len(rows))
	for i := range rows {
		people[i] = &rows[i].EventPersonRow
	}
	return rows, attachPhotos(db, people)
}

func (r *eventRepository) CreateComment(ctx context.Context, comment *entities.EventComment) error {
	if comment.ID == uuid.Nil {
		comment.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Omit("Author").Create(comment).Error
}

func (r *eventRepository) GetComment(ctx context.Context, id uuid.UUID) (*entities.EventComment, error) {
	var c entities.EventComment
	if err := r.db.WithContext(ctx).First(&c, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &c, nil
}

const commentRowSelect = `
	SELECT c.*, COALESCE(au.full_name, '') AS author_name, au.entity_id AS author_entity_id,
	       COALESCE(tu.full_name, '') AS target_name
	FROM event_comments c
	JOIN users au ON au.id = c.author_user_id
	LEFT JOIN users tu ON tu.entity_id = c.target_entity_id`

func (r *eventRepository) commentAuthors(db *gorm.DB, rows []*repository.EventCommentRow) error {
	people := make([]*repository.EventPersonRow, len(rows))
	for i, row := range rows {
		uid := row.AuthorUserID
		people[i] = &repository.EventPersonRow{UserID: &uid}
	}
	if err := attachPhotos(db, people); err != nil {
		return err
	}
	for i, row := range rows {
		row.AuthorPhoto = people[i].Photo
	}
	return nil
}

func (r *eventRepository) ListComments(ctx context.Context, filter repository.CommentFilter) ([]repository.EventCommentRow, int64, error) {
	db := r.db.WithContext(ctx)
	where := `c.event_id = @event AND c.target_entity_id = @target AND c.deleted_at IS NULL
		AND au.deleted_at IS NULL AND au.status <> 'banned'`
	args := map[string]any{"event": filter.EventID, "target": filter.TargetEntityID}
	if filter.HiddenFor != nil {
		where += ` AND NOT EXISTS (SELECT 1 FROM blocked_entity_ids(@viewer) b WHERE b.entity_id = au.entity_id)`
		args["viewer"] = *filter.HiddenFor
	}

	var total int64
	if err := db.Raw(`SELECT count(*) FROM event_comments c JOIN users au ON au.id = c.author_user_id
		WHERE c.parent_id IS NULL AND `+where, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	page := filter.Page.Normalize()
	args["limit"], args["offset"] = page.Size, page.Offset()
	var top []repository.EventCommentRow
	if err := db.Raw(commentRowSelect+` WHERE c.parent_id IS NULL AND `+where+`
		ORDER BY c.created_at, c.id LIMIT @limit OFFSET @offset`, args).Scan(&top).Error; err != nil {
		return nil, 0, err
	}
	if len(top) == 0 {
		return top, total, nil
	}

	ids := make([]uuid.UUID, len(top))
	for i := range top {
		ids[i] = top[i].ID
	}
	args["parents"] = ids
	var replies []repository.EventCommentRow
	if err := db.Raw(commentRowSelect+` WHERE c.parent_id IN @parents AND `+where+`
		ORDER BY c.created_at, c.id`, args).Scan(&replies).Error; err != nil {
		return nil, 0, err
	}

	all := make([]*repository.EventCommentRow, 0, len(top)+len(replies))
	for i := range top {
		all = append(all, &top[i])
	}
	for i := range replies {
		all = append(all, &replies[i])
	}
	if err := r.commentAuthors(db, all); err != nil {
		return nil, 0, err
	}
	index := map[uuid.UUID]int{}
	for i := range top {
		index[top[i].ID] = i
	}
	for _, reply := range replies {
		if i, ok := index[*reply.ParentID]; ok {
			top[i].Replies = append(top[i].Replies, reply)
		}
	}
	return top, total, nil
}

func (r *eventRepository) ListEventComments(ctx context.Context, eventID uuid.UUID, page repository.Page) ([]repository.EventCommentRow, int64, error) {
	db := r.db.WithContext(ctx)
	var total int64
	if err := db.Model(&entities.EventComment{}).Where("event_id = ?", eventID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page = page.Normalize()
	var rows []repository.EventCommentRow
	err := db.Raw(commentRowSelect+` WHERE c.event_id = ? ORDER BY c.created_at DESC, c.id LIMIT ? OFFSET ?`,
		eventID, page.Size, page.Offset()).Scan(&rows).Error
	return rows, total, err
}

func (r *eventRepository) DeleteComment(ctx context.Context, id uuid.UUID, byUser, byAdmin *uuid.UUID, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.EventComment{}).
		Where("id = ? AND deleted_at IS NULL", id).
		Updates(map[string]any{"deleted_at": at, "deleted_by_user_id": byUser, "deleted_by_admin_id": byAdmin})
	return res.RowsAffected > 0, res.Error
}

const resultRowSelect = `
	SELECT r.entity_id, r.likes, r.rank, r.reached_at, u.id AS user_id, COALESCE(u.full_name, '') AS name,
	       COALESCE(u.age, 0) AS age, u.verified_at
	FROM event_results r
	LEFT JOIN users u ON u.entity_id = r.entity_id`

func (r *eventRepository) Results(ctx context.Context, eventID uuid.UUID, page repository.Page) ([]repository.EventResultRow, int64, error) {
	db := r.db.WithContext(ctx)
	var total int64
	if err := db.Model(&entities.EventResult{}).Where("event_id = ?", eventID).Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page = page.Normalize()
	var rows []repository.EventResultRow
	if err := db.Raw(resultRowSelect+` WHERE r.event_id = ? ORDER BY r.rank LIMIT ? OFFSET ?`,
		eventID, page.Size, page.Offset()).Scan(&rows).Error; err != nil {
		return nil, 0, err
	}
	people := make([]*repository.EventPersonRow, len(rows))
	for i := range rows {
		people[i] = &rows[i].EventPersonRow
	}
	return rows, total, attachPhotos(db, people)
}

func (r *eventRepository) ResultFor(ctx context.Context, eventID, entityID uuid.UUID) (*repository.EventResultRow, error) {
	db := r.db.WithContext(ctx)
	var rows []repository.EventResultRow
	if err := db.Raw(resultRowSelect+` WHERE r.event_id = ? AND r.entity_id = ?`, eventID, entityID).Scan(&rows).Error; err != nil {
		return nil, err
	}
	if len(rows) == 0 {
		return nil, nil
	}
	return &rows[0], attachPhotos(db, []*repository.EventPersonRow{&rows[0].EventPersonRow})
}
