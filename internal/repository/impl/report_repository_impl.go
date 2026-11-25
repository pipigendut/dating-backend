package impl

import (
	"context"
	"database/sql"
	"strings"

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

	var msgs []entities.ReportMessage
	err = db.Raw(`
		SELECT * FROM (
			SELECT m.sender_id, COALESCE(u.full_name, '') AS sender_name, m.type,
			       CASE WHEN m.type IN ('text', 'gif') THEN m.content ELSE '' END AS content,
			       m.created_at AS sent_at
			FROM messages m
			LEFT JOIN users u ON u.id = m.sender_id
			WHERE m.conversation_id = ? AND m.deleted_at IS NULL
			ORDER BY m.created_at DESC
			LIMIT ?
		) last ORDER BY sent_at`, conversationID, limit).Scan(&msgs).Error
	return msgs, true, err
}

const reportItemSelect = `
	SELECT r.*,
	       COALESCE(ru.full_name, '') AS reporter_name,
	       e.type AS target_type,
	       tu.id AS target_user_id,
	       COALESCE(tu.full_name, g.name, '') AS target_name,
	       (SELECT count(*) FROM user_reports o WHERE o.reported_entity_id = r.reported_entity_id AND o.status = 'open') AS open_on_target,
	       (SELECT count(*) FROM user_reports o WHERE o.reporter_user_id = r.reporter_user_id) AS reporter_total,
	       COALESCE(a.name, '') AS resolved_by_name,
	       COALESCE(au.full_name, '') AS action_user_name
	FROM user_reports r
	JOIN entities e ON e.id = r.reported_entity_id
	LEFT JOIN users ru ON ru.id = r.reporter_user_id
	LEFT JOIN users tu ON tu.entity_id = r.reported_entity_id
	LEFT JOIN groups g ON g.entity_id = r.reported_entity_id
	LEFT JOIN admins a ON a.id = r.resolved_by_admin_id
	LEFT JOIN users au ON au.id = r.action_user_id`

func (r *reportRepository) List(ctx context.Context, filter repository.ReportFilter) ([]repository.ReportItem, int64, error) {
	var where []string
	args := map[string]any{}
	if filter.Status != "" {
		where = append(where, "r.status = @status")
		args["status"] = filter.Status
	}
	if filter.UserID != nil {
		where = append(where, `(r.reported_entity_id IN (SELECT entity_id FROM users WHERE id = @user)
			OR r.reported_entity_id IN (SELECT g2.entity_id FROM groups g2 JOIN group_members gm ON gm.group_id = g2.id WHERE gm.user_id = @user))`)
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

func (r *reportRepository) EntityUserIDs(ctx context.Context, entityID uuid.UUID) ([]uuid.UUID, error) {
	var ids []uuid.UUID
	err := r.db.WithContext(ctx).Raw("SELECT user_id FROM entity_user_ids(?)", entityID).Scan(&ids).Error
	return ids, err
}

func resolutionUpdates(res repository.ReportResolution) map[string]any {
	return map[string]any{
		"status":               res.Status,
		"resolved_at":          res.At,
		"resolved_by_admin_id": res.AdminID,
		"resolution_note":      res.Note,
		"action_user_id":       res.ActionUserID,
		"updated_at":           res.At,
	}
}

func (r *reportRepository) Resolve(ctx context.Context, id uuid.UUID, res repository.ReportResolution) (bool, error) {
	tx := r.db.WithContext(ctx).Model(&entities.UserReport{}).
		Where("id = ? AND status = ?", id, entities.ReportStatusOpen).
		Updates(resolutionUpdates(res))
	return tx.RowsAffected > 0, tx.Error
}

func (r *reportRepository) ResolveOpenOnEntity(ctx context.Context, entityID uuid.UUID, res repository.ReportResolution) (int64, error) {
	tx := r.db.WithContext(ctx).Model(&entities.UserReport{}).
		Where("reported_entity_id = ? AND status = ?", entityID, entities.ReportStatusOpen).
		Updates(resolutionUpdates(res))
	return tx.RowsAffected, tx.Error
}
