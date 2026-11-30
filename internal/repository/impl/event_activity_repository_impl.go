package impl

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// What participants do in an event: likes, matches, chats,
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
		res = tx.Clauses(clause.OnConflict{DoNothing: true}).
			Create(&entities.EventMatch{ID: uuid.New(), CreatedAt: at, EventID: eventID, Entity1ID: e1, Entity2ID: e2})
		out.Matched = res.RowsAffected > 0 // 0: matched already (both liked at the same time)
		return res.Error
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
		res = tx.Where("event_id = ? AND entity1_id = ? AND entity2_id = ?", eventID, e1, e2).Delete(&entities.EventMatch{})
		out.MatchEnded = res.RowsAffected > 0
		return res.Error
	})
	return out, err
}

// startChat returns the pair's chat in the event, creating it (with the
// users behind both sides) if they have none.
func startChat(tx *gorm.DB, eventID, a, b uuid.UUID, at time.Time) (uuid.UUID, error) {
	e1, e2 := orderedPair(a, b)
	var existing []uuid.UUID
	if err := tx.Model(&entities.Conversation{}).
		Where("event_id = ? AND event_entity1_id = ? AND event_entity2_id = ?", eventID, e1, e2).
		Pluck("id", &existing).Error; err != nil {
		return uuid.Nil, err
	}
	if len(existing) > 0 {
		return existing[0], nil
	}
	var userIDs []uuid.UUID
	if err := tx.Raw("SELECT user_id FROM entity_user_ids(?) UNION SELECT user_id FROM entity_user_ids(?)", e1, e2).
		Scan(&userIDs).Error; err != nil {
		return uuid.Nil, err
	}
	conv := &entities.Conversation{
		Type: entities.ConversationTypeEvent, EventID: &eventID, EventEntity1ID: &e1, EventEntity2ID: &e2,
		LastMessageAt: at, VisibleAt: at,
	}
	conv.ID = uuid.New()
	// Two people opening the chat at once: the second finds the first's.
	res := tx.Omit(clause.Associations).Clauses(clause.OnConflict{DoNothing: true}).Create(conv)
	if res.Error != nil {
		return uuid.Nil, res.Error
	}
	if res.RowsAffected == 0 {
		return startChat(tx, eventID, a, b, at)
	}
	for _, uid := range userIDs {
		p := &entities.ConversationParticipant{ConversationID: conv.ID, UserID: uid}
		p.ID = uuid.New()
		if err := tx.Omit(clause.Associations).Create(p).Error; err != nil {
			return uuid.Nil, err
		}
	}
	return conv.ID, nil
}

func (r *eventRepository) OpenChat(ctx context.Context, eventID, a, b uuid.UUID, at time.Time) (uuid.UUID, bool, error) {
	var id uuid.UUID
	closed := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		open, err := lockOngoing(tx, eventID)
		if err != nil || !open {
			closed = !open
			return err
		}
		id, err = startChat(tx, eventID, a, b, at)
		return err
	})
	return id, closed, err
}

func (r *eventRepository) ChatBetween(ctx context.Context, eventID, a, b uuid.UUID) (*uuid.UUID, error) {
	e1, e2 := orderedPair(a, b)
	var ids []uuid.UUID
	err := r.db.WithContext(ctx).Model(&entities.Conversation{}).
		Where("event_id = ? AND event_entity1_id = ? AND event_entity2_id = ?", eventID, e1, e2).
		Pluck("id", &ids).Error
	if err != nil || len(ids) == 0 {
		return nil, err
	}
	return &ids[0], nil
}

func (r *eventRepository) Chats(ctx context.Context, eventID, entityID uuid.UUID) ([]repository.EventChatRow, error) {
	db := r.db.WithContext(ctx)
	var rows []repository.EventChatRow
	err := db.Raw(`
		SELECT other.id AS entity_id, u.id AS user_id, COALESCE(u.full_name, '') AS name, u.date_of_birth, u.verified_at,
		       c.id AS conversation_id, COALESCE(lm.content, '') AS last_message, lm.created_at AS last_message_at,
		       EXISTS (SELECT 1 FROM event_matches m WHERE m.event_id = c.event_id
		               AND m.entity1_id = c.event_entity1_id AND m.entity2_id = c.event_entity2_id) AS matched
		FROM conversations c
		JOIN entities other ON other.id = CASE WHEN c.event_entity1_id = @me THEN c.event_entity2_id ELSE c.event_entity1_id END
		LEFT JOIN users u ON u.entity_id = other.id
		LEFT JOIN messages lm ON lm.id = c.last_message_id
		WHERE c.event_id = @event AND c.deleted_at IS NULL AND (c.event_entity1_id = @me OR c.event_entity2_id = @me)
		  AND (u.id IS NULL OR (u.deleted_at IS NULL AND u.status <> 'banned'))
		ORDER BY COALESCE(lm.created_at, c.created_at) DESC`,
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

func (r *eventRepository) RevealMatches(ctx context.Context, eventID uuid.UUID, at time.Time) (map[uuid.UUID]int, error) {
	counts := map[uuid.UUID]int{}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var matches []entities.EventMatch
		if err := tx.Where("event_id = ?", eventID).Find(&matches).Error; err != nil {
			return err
		}
		for _, m := range matches {
			if _, err := startChat(tx, eventID, m.Entity1ID, m.Entity2ID, at); err != nil {
				return err
			}
			counts[m.Entity1ID]++
			counts[m.Entity2ID]++
		}
		return nil
	})
	return counts, err
}

func (r *eventRepository) MatchPairs(ctx context.Context, eventID uuid.UUID, q string, page repository.Page) ([]repository.EventMatchPairRow, int64, error) {
	db := r.db.WithContext(ctx)
	page = page.Normalize()
	from := `
		FROM event_matches m
		LEFT JOIN users ua ON ua.entity_id = m.entity1_id
		LEFT JOIN users ub ON ub.entity_id = m.entity2_id
		WHERE m.event_id = @event`
	args := []any{sql.Named("event", eventID)}
	if q = strings.TrimSpace(q); q != "" {
		from += ` AND (ua.full_name ILIKE @q OR ub.full_name ILIKE @q)`
		args = append(args, sql.Named("q", "%"+escapeLike(q)+"%"))
	}
	var total int64
	if err := db.Raw(`SELECT count(*) `+from, args...).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	type flat struct {
		MatchID                    uuid.UUID
		MatchedAt                  time.Time
		AEntityID, BEntityID       uuid.UUID
		AUserID, BUserID           *uuid.UUID
		AName, BName               string
		ADateOfBirth, BDateOfBirth *time.Time
		AVerifiedAt, BVerifiedAt   *time.Time
	}
	var flats []flat
	if err := db.Raw(`
		SELECT m.id AS match_id, m.created_at AS matched_at,
		       m.entity1_id AS a_entity_id, ua.id AS a_user_id, COALESCE(ua.full_name, '') AS a_name, ua.date_of_birth AS a_date_of_birth, ua.verified_at AS a_verified_at,
		       m.entity2_id AS b_entity_id, ub.id AS b_user_id, COALESCE(ub.full_name, '') AS b_name, ub.date_of_birth AS b_date_of_birth, ub.verified_at AS b_verified_at
		`+from+` ORDER BY m.created_at DESC LIMIT @limit OFFSET @offset`,
		append(args, sql.Named("limit", page.Size), sql.Named("offset", page.Offset()))...).Scan(&flats).Error; err != nil {
		return nil, 0, err
	}
	rows := make([]repository.EventMatchPairRow, len(flats))
	people := make([]*repository.EventPersonRow, 0, 2*len(flats))
	for i, f := range flats {
		rows[i] = repository.EventMatchPairRow{
			MatchID: f.MatchID, MatchedAt: f.MatchedAt,
			A: repository.EventPersonRow{EntityID: f.AEntityID, UserID: f.AUserID, Name: f.AName, DateOfBirth: f.ADateOfBirth, VerifiedAt: f.AVerifiedAt},
			B: repository.EventPersonRow{EntityID: f.BEntityID, UserID: f.BUserID, Name: f.BName, DateOfBirth: f.BDateOfBirth, VerifiedAt: f.BVerifiedAt},
		}
		people = append(people, &rows[i].A, &rows[i].B)
	}
	return rows, total, attachPhotos(db, people)
}

func (r *eventRepository) MatchStats(ctx context.Context, eventID uuid.UUID) (repository.EventMatchStats, error) {
	var st repository.EventMatchStats
	err := r.db.WithContext(ctx).Raw(`
		SELECT (SELECT count(*) FROM event_matches WHERE event_id = @event) AS matches,
		       (SELECT count(DISTINCT e) FROM event_matches m, LATERAL (VALUES (m.entity1_id), (m.entity2_id)) v(e)
		        WHERE m.event_id = @event) AS with_match,
		       (SELECT count(*) FROM event_participants WHERE event_id = @event AND removed_at IS NULL) AS participants`,
		sql.Named("event", eventID)).Scan(&st).Error
	return st, err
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
	       u.date_of_birth, u.verified_at,
	       c.id AS conversation_id, COALESCE(lm.content, '') AS last_message, lm.created_at AS last_message_at
	FROM event_matches m
	JOIN entities other ON other.id = CASE WHEN m.entity1_id = @me THEN m.entity2_id ELSE m.entity1_id END
	LEFT JOIN users u ON u.entity_id = other.id
	LEFT JOIN conversations c ON c.event_id = m.event_id AND c.event_entity1_id = m.entity1_id
	                          AND c.event_entity2_id = m.entity2_id AND c.deleted_at IS NULL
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
	deleted := false
	by := map[string]any{"deleted_at": at, "deleted_by_user_id": byUser, "deleted_by_admin_id": byAdmin}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&entities.EventComment{}).Where("id = ? AND deleted_at IS NULL", id).Updates(by)
		if res.Error != nil || res.RowsAffected == 0 {
			return res.Error
		}
		deleted = true
		// Its replies go with it (a reply has no replies: one level).
		return tx.Model(&entities.EventComment{}).Where("parent_id = ? AND deleted_at IS NULL", id).Updates(by).Error
	})
	return deleted, err
}

const resultRowSelect = `
	SELECT r.entity_id, r.likes, r.rank, r.reached_at, u.id AS user_id, COALESCE(u.full_name, '') AS name,
	       u.date_of_birth, u.verified_at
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
