package impl

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type eventRepository struct {
	db *gorm.DB
}

func NewEventRepository(db *gorm.DB) repository.EventRepository {
	return &eventRepository{db: db}
}

func (r *eventRepository) Create(ctx context.Context, event *entities.Event) error {
	if event.ID == uuid.Nil {
		event.ID = uuid.New()
	}
	return r.db.WithContext(ctx).Omit("Cover", "Organizers").Create(event).Error
}

func (r *eventRepository) Save(ctx context.Context, event *entities.Event) error {
	return r.db.WithContext(ctx).Omit("Cover", "Organizers").Save(event).Error
}

func (r *eventRepository) Get(ctx context.Context, id uuid.UUID) (*entities.Event, error) {
	var event entities.Event
	err := r.db.WithContext(ctx).
		Preload("Cover").
		Preload("Organizers", func(db *gorm.DB) *gorm.DB { return db.Order("created_at") }).
		Preload("Organizers.User").
		First(&event, "id = ?", id).Error
	if err != nil {
		return nil, err
	}
	return &event, nil
}

func (r *eventRepository) List(ctx context.Context, filter repository.EventFilter) ([]entities.Event, int64, error) {
	q := r.db.WithContext(ctx).Model(&entities.Event{})
	if filter.Status != "" {
		q = q.Where("status = ?", filter.Status)
	}
	if s := strings.TrimSpace(filter.Search); s != "" {
		q = q.Where("title ILIKE ?", "%"+s+"%")
	}
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page := filter.Page.Normalize()
	var events []entities.Event
	err := q.Preload("Cover").Order("starts_at DESC, id").Limit(page.Size).Offset(page.Offset()).Find(&events).Error
	return events, total, err
}

// statusStamp is the column that records when an event reached a status.
var statusStamp = map[entities.EventStatus]string{
	entities.EventStatusPublished: "published_at",
	entities.EventStatusOngoing:   "started_at",
	entities.EventStatusEnded:     "ended_at",
	entities.EventStatusCancelled: "cancelled_at",
}

func (r *eventRepository) SetStatus(ctx context.Context, id uuid.UUID, from []entities.EventStatus, to entities.EventStatus, at time.Time) (bool, error) {
	updates := map[string]any{"status": to, "updated_at": at}
	if col, ok := statusStamp[to]; ok {
		updates[col] = at
	}
	moved := false
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		res := tx.Model(&entities.Event{}).Where("id = ? AND status IN ?", id, from).Updates(updates)
		if res.Error != nil {
			return res.Error
		}
		moved = res.RowsAffected > 0
		// The ranking is frozen with the end, in the same transaction: no
		// like can slip in between.
		if moved && to == entities.EventStatusEnded {
			return freezeResults(tx, id)
		}
		return nil
	})
	return moved, err
}

func (r *eventRepository) SetQuota(ctx context.Context, id uuid.UUID, quota int) (bool, error) {
	res := r.db.WithContext(ctx).Exec(`
		UPDATE events SET quota = @quota, updated_at = NOW()
		WHERE id = @id AND @quota >= 1 AND @quota <= max_quota
		  AND @quota >= (SELECT count(*) FROM event_participants p WHERE p.event_id = @id AND p.removed_at IS NULL)`,
		map[string]any{"id": id, "quota": quota})
	return res.RowsAffected > 0, res.Error
}

func (r *eventRepository) AddOrganizer(ctx context.Context, eventID, userID uuid.UUID, adminID *uuid.UUID) error {
	return r.db.WithContext(ctx).Clauses(clause.OnConflict{DoNothing: true}).Create(&entities.EventOrganizer{
		EventID: eventID, UserID: userID, AddedByAdminID: adminID,
	}).Error
}

func (r *eventRepository) RemoveOrganizer(ctx context.Context, eventID, userID uuid.UUID) (bool, error) {
	res := r.db.WithContext(ctx).Where("event_id = ? AND user_id = ?", eventID, userID).Delete(&entities.EventOrganizer{})
	return res.RowsAffected > 0, res.Error
}

func (r *eventRepository) IsOrganizer(ctx context.Context, eventID, userID uuid.UUID) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.EventOrganizer{}).
		Where("event_id = ? AND user_id = ?", eventID, userID).Count(&n).Error
	return n > 0, err
}

func (r *eventRepository) OngoingOrganizedTitles(ctx context.Context, userID uuid.UUID) ([]string, error) {
	var titles []string
	err := r.db.WithContext(ctx).Table("events e").
		Joins("JOIN event_organizers o ON o.event_id = e.id").
		Where("o.user_id = ? AND e.status = ?", userID, entities.EventStatusOngoing).
		Order("e.title").Pluck("e.title", &titles).Error
	return titles, err
}

func (r *eventRepository) IsParticipant(ctx context.Context, eventID, entityID uuid.UUID) (bool, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.EventParticipant{}).
		Where("event_id = ? AND entity_id = ? AND removed_at IS NULL", eventID, entityID).Count(&n).Error
	return n > 0, err
}

func (r *eventRepository) CountParticipants(ctx context.Context, eventID uuid.UUID) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.EventParticipant{}).
		Where("event_id = ? AND removed_at IS NULL", eventID).Count(&n).Error
	return n, err
}

func (r *eventRepository) ListParticipants(ctx context.Context, filter repository.ParticipantFilter) ([]repository.EventParticipantRow, int64, error) {
	// Banned and deleted accounts are left out of the list.
	where := `p.event_id = @event AND p.removed_at IS NULL AND (u.id IS NULL OR (u.deleted_at IS NULL AND u.status <> 'banned'))`
	args := map[string]any{"event": filter.EventID}
	if filter.HiddenFor != nil {
		where += ` AND p.entity_id <> @viewer AND NOT EXISTS (SELECT 1 FROM blocked_entity_ids(@viewer) b WHERE b.entity_id = p.entity_id)`
		args["viewer"] = *filter.HiddenFor
	}
	from := `
		FROM event_participants p
		JOIN entities e ON e.id = p.entity_id
		LEFT JOIN users u ON u.entity_id = e.id
		WHERE ` + where

	db := r.db.WithContext(ctx)
	var total int64
	if err := db.Raw("SELECT count(*)"+from, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	page := filter.Page.Normalize()
	args["limit"], args["offset"] = page.Size, page.Offset()
	var rows []repository.EventParticipantRow
	err := db.Raw(`
		SELECT p.entity_id, e.type AS entity_type, u.id AS user_id, COALESCE(u.full_name, '') AS name,
		       COALESCE(u.age, 0) AS age, u.verified_at, p.joined_at`+from+`
		ORDER BY p.joined_at DESC, p.entity_id
		LIMIT @limit OFFSET @offset`, args).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return rows, total, err
	}

	var userIDs []uuid.UUID
	for _, row := range rows {
		if row.UserID != nil {
			userIDs = append(userIDs, *row.UserID)
		}
	}
	var photos []entities.Photo
	if len(userIDs) > 0 {
		if err := db.Preload("Media").Where("user_id IN ? AND is_main", userIDs).Find(&photos).Error; err != nil {
			return nil, 0, err
		}
	}
	byUser := map[uuid.UUID]*entities.Media{}
	for i := range photos {
		byUser[photos[i].UserID] = photos[i].Media
	}
	for i := range rows {
		if rows[i].UserID != nil {
			rows[i].Photo = byUser[*rows[i].UserID]
		}
	}
	return rows, total, nil
}

func (r *eventRepository) RemoveParticipant(ctx context.Context, eventID, entityID uuid.UUID, byUser, byAdmin *uuid.UUID, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.EventParticipant{}).
		Where("event_id = ? AND entity_id = ? AND removed_at IS NULL", eventID, entityID).
		Updates(map[string]any{"removed_at": at, "removed_by_user_id": byUser, "removed_by_admin_id": byAdmin})
	return res.RowsAffected > 0, res.Error
}

func (r *eventRepository) CreateInvite(ctx context.Context, invite *entities.EventInvite) (bool, error) {
	if invite.ID == uuid.Nil {
		invite.ID = uuid.New()
	}
	// The partial unique index allows one pending direct invite per person.
	// Its predicate is written as a literal: Postgres cannot match a bound
	// parameter to it.
	res := r.db.WithContext(ctx).Omit("Event", "Invitee", "UsedBy").Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "event_id"}, {Name: "invitee_user_id"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "kind = 'direct' AND status = 'pending'"}}},
		DoNothing:   true,
	}).Create(invite)
	return res.RowsAffected > 0, res.Error
}

func (r *eventRepository) GetInvite(ctx context.Context, id uuid.UUID) (*entities.EventInvite, error) {
	var invite entities.EventInvite
	if err := r.db.WithContext(ctx).Preload("Event.Cover").First(&invite, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &invite, nil
}

func (r *eventRepository) GetInviteByTokenHash(ctx context.Context, tokenHash string) (*entities.EventInvite, error) {
	var invite entities.EventInvite
	if err := r.db.WithContext(ctx).Preload("Event.Cover").First(&invite, "token_hash = ?", tokenHash).Error; err != nil {
		return nil, err
	}
	return &invite, nil
}

func (r *eventRepository) ListInvites(ctx context.Context, eventID uuid.UUID, page repository.Page) ([]entities.EventInvite, int64, error) {
	q := r.db.WithContext(ctx).Model(&entities.EventInvite{}).Where("event_id = ?", eventID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page = page.Normalize()
	var invites []entities.EventInvite
	err := q.Preload("Invitee").Preload("UsedBy").Order("created_at DESC, id").
		Limit(page.Size).Offset(page.Offset()).Find(&invites).Error
	return invites, total, err
}

func (r *eventRepository) RevokeInvite(ctx context.Context, eventID, inviteID uuid.UUID) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.EventInvite{}).
		Where("id = ? AND event_id = ? AND status = ?", inviteID, eventID, entities.EventInvitePending).
		Update("status", entities.EventInviteRevoked)
	return res.RowsAffected > 0, res.Error
}

func (r *eventRepository) DeclineInvite(ctx context.Context, inviteID, userID uuid.UUID, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.EventInvite{}).
		Where("id = ? AND kind = ? AND invitee_user_id = ? AND status = ?", inviteID, entities.EventInviteDirect, userID, entities.EventInvitePending).
		Updates(map[string]any{"status": entities.EventInviteDeclined, "responded_at": at})
	return res.RowsAffected > 0, res.Error
}

func (r *eventRepository) AcceptInvite(ctx context.Context, inviteID, userID, entityID uuid.UUID, at time.Time) (repository.JoinOutcome, error) {
	outcome := repository.Joined
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		lock := clause.Locking{Strength: "UPDATE"}

		var invite entities.EventInvite
		if err := tx.Clauses(lock).First(&invite, "id = ?", inviteID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				outcome = repository.JoinInviteUnusable
				return nil
			}
			return err
		}
		if !invite.IsUsable(at) || (invite.Kind == entities.EventInviteDirect && (invite.InviteeUserID == nil || *invite.InviteeUserID != userID)) {
			outcome = repository.JoinInviteUnusable
			return nil
		}

		// Locking the event serialises joins, so the quota holds.
		var event entities.Event
		if err := tx.Clauses(lock).First(&event, "id = ?", invite.EventID).Error; err != nil {
			return err
		}
		if !event.AcceptsMembers() {
			outcome = repository.JoinEventClosed
			return nil
		}

		var n int64
		if err := tx.Model(&entities.EventOrganizer{}).Where("event_id = ? AND user_id = ?", event.ID, userID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			outcome = repository.JoinIsOrganizer
			return nil
		}

		var existing entities.EventParticipant
		err := tx.Where("event_id = ? AND entity_id = ?", event.ID, entityID).First(&existing).Error
		found := err == nil
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if found && existing.RemovedAt == nil {
			outcome = repository.JoinAlreadyMember
			return nil
		}

		var active int64
		if err := tx.Model(&entities.EventParticipant{}).Where("event_id = ? AND removed_at IS NULL", event.ID).Count(&active).Error; err != nil {
			return err
		}
		if active >= int64(event.Quota) {
			outcome = repository.JoinEventFull
			return nil
		}

		if found {
			// Someone removed earlier and invited again.
			if err := tx.Model(&existing).Updates(map[string]any{
				"removed_at": nil, "removed_by_user_id": nil, "removed_by_admin_id": nil,
				"joined_at": at, "invite_id": invite.ID,
			}).Error; err != nil {
				return err
			}
		} else if err := tx.Omit("Entity").Create(&entities.EventParticipant{
			ID: uuid.New(), EventID: event.ID, EntityID: entityID, JoinedAt: at, InviteID: &invite.ID,
		}).Error; err != nil {
			return err
		}

		return tx.Model(&invite).Updates(map[string]any{
			"status": entities.EventInviteAccepted, "responded_at": at, "used_by_user_id": userID,
		}).Error
	})
	return outcome, err
}

func (r *eventRepository) MyEvents(ctx context.Context, userID uuid.UUID, entityIDs []uuid.UUID, now time.Time) (repository.MyEvents, error) {
	var out repository.MyEvents
	db := r.db.WithContext(ctx)
	visible := []entities.EventStatus{entities.EventStatusPublished, entities.EventStatusOngoing, entities.EventStatusEnded}

	err := db.Preload("Event.Cover").
		Joins("JOIN events ev ON ev.id = event_invites.event_id").
		Where("event_invites.kind = ? AND event_invites.invitee_user_id = ? AND event_invites.status = ? AND event_invites.expires_at > ?",
			entities.EventInviteDirect, userID, entities.EventInvitePending, now).
		Where("ev.status IN ?", visible).
		Order("event_invites.created_at DESC").
		Find(&out.Invitations).Error
	if err != nil {
		return out, err
	}

	if len(entityIDs) > 0 {
		err = db.Preload("Cover").
			Where("status <> ?", entities.EventStatusDraft).
			Where("id IN (SELECT event_id FROM event_participants WHERE entity_id IN ? AND removed_at IS NULL)", entityIDs).
			Order("starts_at DESC").
			Find(&out.Participating).Error
		if err != nil {
			return out, err
		}
	}

	err = db.Preload("Cover").
		Where("status <> ?", entities.EventStatusDraft).
		Where("id IN (SELECT event_id FROM event_organizers WHERE user_id = ?)", userID).
		Order("starts_at DESC").
		Find(&out.Organizing).Error
	return out, err
}
