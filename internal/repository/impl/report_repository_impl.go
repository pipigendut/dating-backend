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

type reportRepository struct {
	db *gorm.DB
}

func NewReportRepository(db *gorm.DB) repository.ReportRepository {
	return &reportRepository{db: db}
}

func (r *reportRepository) Create(ctx context.Context, report *entities.UserReport) (bool, error) {
	if report.ID == uuid.Nil {
		report.ID = uuid.New()
	}
	// The partial unique index allows one open report per reporter and target.
	// Its predicate must be written as a literal: Postgres cannot match a
	// bound parameter to the index predicate.
	res := r.db.WithContext(ctx).Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "reporter_user_id"}, {Name: "reported_entity_id"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "status = 'open'"}}},
		DoNothing:   true,
	}).Create(report)
	return res.RowsAffected > 0, res.Error
}

func (r *reportRepository) ChatEvidence(ctx context.Context, conversationID, reporterUserID, reportedEntityID uuid.UUID, limit int) ([]entities.ReportMessage, bool, error) {
	db := r.db.WithContext(ctx)
	var ok bool
	// The reporter takes part in the chat, and the reported entity is one of
	// its two sides or one of the other people in it.
	err := db.Raw(`
		SELECT EXISTS (
			SELECT 1
			FROM conversations c
			JOIN conversation_participants me ON me.conversation_id = c.id AND me.user_id = @reporter
			LEFT JOIN matches m ON m.id = c.entity_id
			WHERE c.id = @conv AND c.deleted_at IS NULL
			  AND (@entity IN (m.entity1_id, m.entity2_id)
			       OR @entity IN (SELECT u.entity_id
			                      FROM conversation_participants p JOIN users u ON u.id = p.user_id
			                      WHERE p.conversation_id = c.id AND p.user_id <> @reporter))
		)`, sql.Named("conv", conversationID), sql.Named("reporter", reporterUserID), sql.Named("entity", reportedEntityID)).
		Scan(&ok).Error
	if err != nil || !ok {
		return nil, false, err
	}
	msgs, err := r.lastMessages(ctx, conversationID, limit)
	return msgs, true, err
}

// lastMessages returns the last messages of a conversation, oldest first,
// including messages hidden within EndedChatRetention (those of a deleted
// account).
func (r *reportRepository) lastMessages(ctx context.Context, conversationID uuid.UUID, limit int) ([]entities.ReportMessage, error) {
	var msgs []entities.ReportMessage
	err := r.db.WithContext(ctx).Raw(`
		SELECT * FROM (
			SELECT m.sender_id, COALESCE(u.full_name, '') AS sender_name, m.type,
			       CASE WHEN m.type IN ('text', 'gif') THEN m.content ELSE '' END AS content,
			       m.created_at AS sent_at
			FROM messages m
			LEFT JOIN users u ON u.id = m.sender_id
			WHERE m.conversation_id = ? AND (m.deleted_at IS NULL OR m.deleted_at >= ?)
			ORDER BY m.created_at DESC
			LIMIT ?
		) last ORDER BY sent_at`, conversationID, time.Now().Add(-entities.EndedChatRetention), limit).Scan(&msgs).Error
	return msgs, err
}

func (r *reportRepository) LatestChatEvidence(ctx context.Context, reporterUserID, reportedEntityID uuid.UUID, endedSince time.Time, limit int) (uuid.UUID, []entities.ReportMessage, bool, error) {
	var ids []uuid.UUID
	// Open chats: the reporter takes part, and the reported entity is a side
	// of the match or one of the other people in it. Ended chats: no
	// participants are left, so the recorded sides decide: the reporter is
	// behind one side, and the reported entity is the other side or one of
	// the users behind it.
	err := r.db.WithContext(ctx).Raw(`
		WITH mine AS (
			SELECT u.entity_id AS id FROM users u WHERE u.id = @reporter
			UNION
			SELECT g.entity_id FROM groups g JOIN group_members gm ON gm.group_id = g.id WHERE gm.user_id = @reporter
		), theirs AS (
			SELECT CAST(@entity AS uuid) AS id
			UNION
			SELECT u.entity_id FROM users u WHERE u.id IN (SELECT user_id FROM entity_user_ids(@entity))
		), open_chats AS (
			SELECT c.id, c.last_message_at
			FROM conversation_participants me
			JOIN conversations c ON c.id = me.conversation_id AND c.deleted_at IS NULL
			LEFT JOIN matches m ON m.id = c.entity_id
			WHERE me.user_id = @reporter
			  AND (@entity IN (m.entity1_id, m.entity2_id)
			       OR @entity IN (SELECT u.entity_id
			                      FROM conversation_participants p JOIN users u ON u.id = p.user_id
			                      WHERE p.conversation_id = c.id AND p.user_id <> @reporter))
		), ended_chats AS (
			SELECT c.id, c.last_message_at
			FROM conversations c
			WHERE c.deleted_at >= @since
			  AND ((c.ended_entity1_id IN (SELECT id FROM mine) AND c.ended_entity2_id IN (SELECT id FROM theirs))
			    OR (c.ended_entity2_id IN (SELECT id FROM mine) AND c.ended_entity1_id IN (SELECT id FROM theirs)))
		)
		SELECT id FROM (SELECT * FROM open_chats UNION ALL SELECT * FROM ended_chats) chats
		ORDER BY last_message_at DESC
		LIMIT 1`,
		sql.Named("reporter", reporterUserID), sql.Named("entity", reportedEntityID), sql.Named("since", endedSince)).
		Scan(&ids).Error
	if err != nil || len(ids) == 0 {
		return uuid.Nil, nil, false, err
	}
	msgs, err := r.lastMessages(ctx, ids[0], limit)
	return ids[0], msgs, err == nil, err
}

const reportItemSelect = `
	SELECT r.*,
	       COALESCE(ru.full_name, '') AS reporter_name,
	       COALESCE(e.type, NULLIF(r.target_type, ''), '') AS target_type,
	       tu.id AS target_user_id,
	       COALESCE(tu.full_name, g.name, NULLIF(r.target_name, ''), '') AS target_name,
	       (e.id IS NULL OR tu.deleted_at IS NOT NULL) AS target_deleted,
	       (SELECT count(*) FROM user_reports o WHERE o.reported_entity_id = r.reported_entity_id AND o.status = 'open') AS open_on_target,
	       (SELECT count(*) FROM user_reports o WHERE o.reporter_user_id = r.reporter_user_id) AS reporter_total,
	       COALESCE(a.name, '') AS resolved_by_name,
	       COALESCE(au.full_name, '') AS action_user_name,
	       COALESCE(ev.title, '') AS event_title
	FROM user_reports r
	LEFT JOIN entities e ON e.id = r.reported_entity_id
	LEFT JOIN users ru ON ru.id = r.reporter_user_id
	LEFT JOIN users tu ON tu.entity_id = r.reported_entity_id
	LEFT JOIN groups g ON g.entity_id = r.reported_entity_id
	LEFT JOIN admins a ON a.id = r.resolved_by_admin_id
	LEFT JOIN users au ON au.id = r.action_user_id
	LEFT JOIN events ev ON ev.id = r.event_id`

func (r *reportRepository) List(ctx context.Context, filter repository.ReportFilter) ([]repository.ReportItem, int64, error) {
	var where []string
	args := map[string]any{}
	if filter.Status != "" {
		where = append(where, "r.status = @status")
		args["status"] = filter.Status
	}
	if filter.UserID != nil {
		// On them, on a group they are in now, or on a group they were in when
		// it was reported (the group may be gone since).
		where = append(where, `(r.reported_entity_id IN (SELECT entity_id FROM users WHERE id = @user)
			OR r.reported_entity_id IN (SELECT g2.entity_id FROM groups g2 JOIN group_members gm ON gm.group_id = g2.id WHERE gm.user_id = @user)
			OR r.target_user_ids @> jsonb_build_array(CAST(@user AS text)))`)
		args["user"] = *filter.UserID
	}
	cond := ""
	if len(where) > 0 {
		cond = " WHERE " + strings.Join(where, " AND ")
	}

	db := r.db.WithContext(ctx)
	var total int64
	if err := db.Raw("SELECT count(*) FROM user_reports r"+cond, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	page := filter.Page.Normalize()
	args["limit"], args["offset"] = page.Size, page.Offset()
	var items []repository.ReportItem
	err := db.Raw(reportItemSelect+cond+" ORDER BY r.created_at DESC, r.id LIMIT @limit OFFSET @offset", args).Scan(&items).Error
	return items, total, err
}

func (r *reportRepository) Get(ctx context.Context, id uuid.UUID) (*repository.ReportItem, error) {
	var items []repository.ReportItem
	if err := r.db.WithContext(ctx).Raw(reportItemSelect+" WHERE r.id = ?", id).Scan(&items).Error; err != nil {
		return nil, err
	}
	if len(items) == 0 {
		return nil, gorm.ErrRecordNotFound
	}
	return &items[0], nil
}

func (r *reportRepository) TargetSnapshot(ctx context.Context, entityID uuid.UUID) (string, string, []uuid.UUID, error) {
	var row struct {
		Type string
		Name string
	}
	db := r.db.WithContext(ctx)
	if err := db.Raw(`
		SELECT e.type, COALESCE(u.full_name, g.name, '') AS name
		FROM entities e
		LEFT JOIN users u ON u.entity_id = e.id
		LEFT JOIN groups g ON g.entity_id = e.id
		WHERE e.id = ?`, entityID).Scan(&row).Error; err != nil {
		return "", "", nil, err
	}
	ids, err := r.EntityUserIDs(ctx, entityID)
	return row.Type, row.Name, ids, err
}

func (r *reportRepository) EntityUserIDs(ctx context.Context, entityID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.db.WithContext(ctx).Raw("SELECT user_id FROM entity_user_ids(?)", entityID).Scan(&ids).Error
	return ids, err
}

// resolve closes the open reports matching where and returns their reporters.
func (r *reportRepository) resolve(ctx context.Context, res repository.ReportResolution, where string, arg uuid.UUID) ([]uuid.UUID, error) {
	var reporters []uuid.UUID
	err := r.db.WithContext(ctx).Raw(`
		UPDATE user_reports
		SET status = @status, resolved_at = @at, resolved_by_admin_id = @admin, resolution_note = @note,
		    action_user_id = @action_user, updated_at = @at
		WHERE `+where+` = @arg AND status = 'open'
		RETURNING reporter_user_id`,
		sql.Named("status", res.Status), sql.Named("at", res.At), sql.Named("admin", res.AdminID),
		sql.Named("note", res.Note), sql.Named("action_user", res.ActionUserID), sql.Named("arg", arg)).
		Scan(&reporters).Error
	return reporters, err
}

func (r *reportRepository) Resolve(ctx context.Context, id uuid.UUID, res repository.ReportResolution) (uuid.UUID, bool, error) {
	reporters, err := r.resolve(ctx, res, "id", id)
	if err != nil || len(reporters) == 0 {
		return uuid.Nil, false, err
	}
	return reporters[0], true, nil
}

func (r *reportRepository) ResolveOpenOnEntity(ctx context.Context, entityID uuid.UUID, res repository.ReportResolution) ([]uuid.UUID, error) {
	return r.resolve(ctx, res, "reported_entity_id", entityID)
}

func (r *reportRepository) RecentEndedChats(ctx context.Context, userID uuid.UUID, since time.Time) ([]repository.EndedChatPartner, error) {
	db := r.db.WithContext(ctx)
	var out []repository.EndedChatPartner
	err := db.Raw(`
		WITH mine AS (
			SELECT u.entity_id AS id FROM users u WHERE u.id = @user
			UNION
			SELECT g.entity_id FROM groups g JOIN group_members gm ON gm.group_id = g.id WHERE gm.user_id = @user
		), ended AS (
			SELECT DISTINCT ON (other) other, ended_at FROM (
				SELECT CASE WHEN c.ended_entity1_id IN (SELECT id FROM mine) THEN c.ended_entity2_id ELSE c.ended_entity1_id END AS other,
				       c.deleted_at AS ended_at
				FROM conversations c
				WHERE c.deleted_at >= @since
				  AND (c.ended_entity1_id IN (SELECT id FROM mine) OR c.ended_entity2_id IN (SELECT id FROM mine))
			) sides
			WHERE other NOT IN (SELECT id FROM mine)
			ORDER BY other, ended_at DESC
		)
		SELECT e.id AS entity_id, e.type AS entity_type,
		       COALESCE(u.full_name, g.name, '') AS name,
		       (u.deleted_at IS NOT NULL) AS account_deleted,
		       ended.ended_at,
		       EXISTS (SELECT 1 FROM user_reports rp
		               WHERE rp.reporter_user_id = @user AND rp.reported_entity_id = e.id AND rp.created_at >= ended.ended_at) AS reported,
		       u.id AS user_id
		FROM ended
		JOIN entities e ON e.id = ended.other
		LEFT JOIN users u ON u.entity_id = e.id
		LEFT JOIN groups g ON g.entity_id = e.id
		ORDER BY ended.ended_at DESC`,
		sql.Named("user", userID), sql.Named("since", since)).Scan(&out).Error
	if err != nil || len(out) == 0 {
		return out, err
	}

	var userIDs []uuid.UUID
	for _, p := range out {
		if p.UserID != nil {
			userIDs = append(userIDs, *p.UserID)
		}
	}
	if len(userIDs) == 0 {
		return out, nil
	}
	var photos []entities.Photo
	if err := db.Preload("Media").Where("user_id IN ? AND is_main", userIDs).Find(&photos).Error; err != nil {
		return nil, err
	}
	byUser := map[uuid.UUID]*entities.Media{}
	for i := range photos {
		byUser[photos[i].UserID] = photos[i].Media
	}
	for i := range out {
		if out[i].UserID != nil {
			out[i].Photo = byUser[*out[i].UserID]
		}
	}
	return out, nil
}
