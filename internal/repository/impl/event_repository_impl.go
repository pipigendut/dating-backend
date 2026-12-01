package impl

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"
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
		       u.date_of_birth, u.verified_at, p.joined_at`+from+`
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
	// The partial unique index allows one pending invite per person.
	// Its predicate is written as a literal: Postgres cannot match a bound
	// parameter to it.
	res := r.db.WithContext(ctx).Omit("Event", "Invitee").Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "event_id"}, {Name: "invitee_user_id"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "status = 'pending'"}}},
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

func (r *eventRepository) ListInvites(ctx context.Context, eventID uuid.UUID, page repository.Page) ([]entities.EventInvite, int64, error) {
	q := r.db.WithContext(ctx).Model(&entities.EventInvite{}).Where("event_id = ?", eventID)
	var total int64
	if err := q.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	page = page.Normalize()
	var invites []entities.EventInvite
	err := q.Preload("Invitee").Order("created_at DESC, id").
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
		Where("id = ? AND invitee_user_id = ? AND status = ?", inviteID, userID, entities.EventInvitePending).
		Updates(map[string]any{"status": entities.EventInviteDeclined, "responded_at": at})
	return res.RowsAffected > 0, res.Error
}

func (r *eventRepository) AcceptInvite(ctx context.Context, inviteID, userID, entityID uuid.UUID, at time.Time) (repository.JoinOutcome, error) {
	outcome := repository.Joined
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var invite entities.EventInvite
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&invite, "id = ?", inviteID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				outcome = repository.JoinInviteUnusable
				return nil
			}
			return err
		}
		if !invite.IsUsable(at) || invite.InviteeUserID != userID {
			outcome = repository.JoinInviteUnusable
			return nil
		}
		var err error
		if outcome, err = addParticipant(tx, invite.EventID, userID, entityID, at, &invite.ID, nil); err != nil || outcome != repository.Joined {
			return err
		}
		return tx.Model(&invite).Updates(map[string]any{"status": entities.EventInviteAccepted, "responded_at": at}).Error
	})
	return outcome, err
}

// addParticipant makes the entity an active participant, inside tx: it
// locks the event row so concurrent joins cannot pass the quota. inviteID or
// requestID records how they came in.
func addParticipant(tx *gorm.DB, eventID, userID, entityID uuid.UUID, at time.Time, inviteID, requestID *uuid.UUID) (repository.JoinOutcome, error) {
	var event entities.Event
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&event, "id = ?", eventID).Error; err != nil {
		return 0, err
	}
	if !event.AcceptsMembers() {
		return repository.JoinEventClosed, nil
	}

	var n int64
	if err := tx.Model(&entities.EventOrganizer{}).Where("event_id = ? AND user_id = ?", event.ID, userID).Count(&n).Error; err != nil {
		return 0, err
	}
	if n > 0 {
		return repository.JoinIsOrganizer, nil
	}

	var existing entities.EventParticipant
	err := tx.Where("event_id = ? AND entity_id = ?", event.ID, entityID).First(&existing).Error
	found := err == nil
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return 0, err
	}
	if found && existing.RemovedAt == nil {
		return repository.JoinAlreadyMember, nil
	}

	var active int64
	if err := tx.Model(&entities.EventParticipant{}).Where("event_id = ? AND removed_at IS NULL", event.ID).Count(&active).Error; err != nil {
		return 0, err
	}
	if active >= int64(event.Quota) {
		return repository.JoinEventFull, nil
	}

	if found {
		// Someone removed earlier who came back in.
		return repository.Joined, tx.Model(&existing).Updates(map[string]any{
			"removed_at": nil, "removed_by_user_id": nil, "removed_by_admin_id": nil,
			"joined_at": at, "invite_id": inviteID, "join_request_id": requestID,
		}).Error
	}
	return repository.Joined, tx.Omit("Entity").Create(&entities.EventParticipant{
		ID: uuid.New(), EventID: event.ID, EntityID: entityID, JoinedAt: at, InviteID: inviteID, JoinRequestID: requestID,
	}).Error
}

// Membership in SQL, for an event aliased e (named args: user, entity, now).
const (
	eventLive    = `e.status IN ('published', 'ongoing')`
	eventTakesIn = `e.id IN (SELECT event_id FROM event_participants WHERE entity_id = @entity AND removed_at IS NULL)`
	eventRuns    = `e.id IN (SELECT event_id FROM event_organizers WHERE user_id = @user)`
	eventMine    = `(` + eventTakesIn + ` OR ` + eventRuns + `)`
	eventInvited = `EXISTS (SELECT 1 FROM event_invites i WHERE i.event_id = e.id AND i.invitee_user_id = @user
		AND i.status = 'pending' AND i.expires_at > @now)`
	eventCount = `(SELECT count(*) FROM event_participants p WHERE p.event_id = e.id AND p.removed_at IS NULL)`
)

func (r *eventRepository) ListEvents(ctx context.Context, f repository.EventListFilter) ([]repository.EventListRow, int64, error) {
	db := r.db.WithContext(ctx)
	args := map[string]any{"user": f.UserID, "entity": f.EntityID, "now": f.Now}
	where := []string{}
	switch f.Section {
	case repository.EventSectionMine:
		where = append(where, eventLive)
		switch {
		case f.Organizer == nil:
			where = append(where, eventMine)
		case *f.Organizer:
			where = append(where, eventRuns)
		default:
			where = append(where, eventTakesIn)
		}
	case repository.EventSectionPast:
		where = append(where, `e.status IN ('ended', 'cancelled')`, eventMine)
	case repository.EventSectionInvitations:
		where = append(where, eventLive, eventInvited, `NOT `+eventMine)
	case repository.EventSectionPublic:
		where = append(where, eventLive, `e.visibility = 'public'`, `NOT `+eventMine, `NOT `+eventInvited)
	default:
		return nil, 0, fmt.Errorf("unknown event section %q", f.Section)
	}
	if q := strings.TrimSpace(f.Q); q != "" {
		where = append(where, `(e.title ILIKE @q OR e.location ILIKE @q OR e.city ILIKE @q)`)
		args["q"] = "%" + escapeLike(q) + "%"
	}
	if c := strings.TrimSpace(f.City); c != "" {
		where = append(where, `lower(e.city) = lower(@city)`)
		args["city"] = c
	}
	if f.PlacesLeft {
		where = append(where, eventCount+` < e.quota`)
	}
	switch f.When {
	case repository.EventWhenNow:
		where = append(where, `e.status = 'ongoing'`)
	case repository.EventWhenToday:
		where = append(where, `(e.status = 'ongoing' OR e.starts_at < @until)`)
		args["until"] = f.DayEnd
	case repository.EventWhenWeek:
		where = append(where, `(e.status = 'ongoing' OR e.starts_at < @until)`)
		args["until"] = f.Now.Add(7 * 24 * time.Hour)
	case repository.EventWhenMonth:
		where = append(where, `(e.status = 'ongoing' OR e.starts_at < @until)`)
		args["until"] = f.Now.Add(30 * 24 * time.Hour)
	}
	from := ` FROM events e WHERE ` + strings.Join(where, ` AND `)

	var total int64
	if err := db.Raw(`SELECT count(*)`+from, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	// Happening now (ending soonest) first, then the soonest to start; past
	// events, the latest first.
	order := ` ORDER BY CASE WHEN e.status = 'ongoing' THEN 0 ELSE 1 END,
		CASE WHEN e.status = 'ongoing' THEN e.ends_at END, e.starts_at, e.id`
	if f.Section == repository.EventSectionPast {
		order = ` ORDER BY COALESCE(e.ended_at, e.cancelled_at, e.ends_at) DESC, e.id`
	}
	page := f.Page.Normalize()
	args["limit"], args["offset"] = page.Size, page.Offset()
	type row struct {
		ID               uuid.UUID
		ParticipantCount int
		Organizer        bool
		InviteID         *uuid.UUID
		InviteExpiresAt  *time.Time
	}
	var rows []row
	err := db.Raw(`SELECT e.id, `+eventCount+` AS participant_count,
		EXISTS (SELECT 1 FROM event_organizers o WHERE o.event_id = e.id AND o.user_id = @user) AS organizer,
		(SELECT i.id FROM event_invites i WHERE i.event_id = e.id AND i.invitee_user_id = @user
			AND i.status = 'pending' AND i.expires_at > @now ORDER BY i.created_at DESC LIMIT 1) AS invite_id,
		(SELECT i.expires_at FROM event_invites i WHERE i.event_id = e.id AND i.invitee_user_id = @user
			AND i.status = 'pending' AND i.expires_at > @now ORDER BY i.created_at DESC LIMIT 1) AS invite_expires_at`+
		from+order+` LIMIT @limit OFFSET @offset`, args).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return []repository.EventListRow{}, total, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	var events []entities.Event
	if err := db.Preload("Cover").Where("id IN ?", ids).Find(&events).Error; err != nil {
		return nil, 0, err
	}
	byID := make(map[uuid.UUID]entities.Event, len(events))
	for _, e := range events {
		byID[e.ID] = e
	}
	out := make([]repository.EventListRow, 0, len(rows))
	for _, rw := range rows {
		if e, ok := byID[rw.ID]; ok {
			out = append(out, repository.EventListRow{
				Event: e, ParticipantCount: rw.ParticipantCount, Organizer: rw.Organizer,
				InviteID: rw.InviteID, InviteExpiresAt: rw.InviteExpiresAt,
			})
		}
	}
	return out, total, nil
}

func (r *eventRepository) EventCities(ctx context.Context, userID, entityID uuid.UUID, now time.Time) ([]string, error) {
	cities := []string{}
	err := r.db.WithContext(ctx).Raw(`
		SELECT DISTINCT e.city FROM events e
		WHERE e.city <> '' AND `+eventLive+` AND (e.visibility = 'public' OR `+eventMine+` OR `+eventInvited+`)
		ORDER BY e.city`, map[string]any{"user": userID, "entity": entityID, "now": now}).Scan(&cities).Error
	return cities, err
}

func (r *eventRepository) PendingInvite(ctx context.Context, eventID, userID uuid.UUID, now time.Time) (*entities.EventInvite, error) {
	var invites []entities.EventInvite
	err := r.db.WithContext(ctx).
		Where("event_id = ? AND invitee_user_id = ? AND status = ? AND expires_at > ?", eventID, userID, entities.EventInvitePending, now).
		Order("created_at DESC").Limit(1).Find(&invites).Error
	if err != nil || len(invites) == 0 {
		return nil, err
	}
	return &invites[0], nil
}

func (r *eventRepository) GetByInviteCode(ctx context.Context, code string) (*entities.Event, error) {
	var event entities.Event
	err := r.db.WithContext(ctx).Preload("Cover").Preload("Organizers.User").First(&event, "invite_code = ?", code).Error
	if err != nil {
		return nil, err
	}
	return &event, nil
}

func (r *eventRepository) SetInviteCode(ctx context.Context, eventID uuid.UUID, code string) error {
	err := r.db.WithContext(ctx).Model(&entities.Event{}).Where("id = ?", eventID).
		Updates(map[string]any{"invite_code": code, "updated_at": time.Now()}).Error
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "events_invite_code_key" {
		return repository.ErrInviteCodeTaken
	}
	return err
}

func (r *eventRepository) GetByShareToken(ctx context.Context, token string) (*entities.Event, error) {
	var event entities.Event
	err := r.db.WithContext(ctx).
		Preload("Cover").
		Preload("Organizers.User").
		First(&event, "share_token = ?", token).Error
	if err != nil {
		return nil, err
	}
	return &event, nil
}

func (r *eventRepository) SetShareToken(ctx context.Context, eventID uuid.UUID, token string) error {
	return r.db.WithContext(ctx).Model(&entities.Event{}).Where("id = ?", eventID).
		Updates(map[string]any{"share_token": token, "updated_at": time.Now()}).Error
}

func (r *eventRepository) LatestJoinRequests(ctx context.Context, userID uuid.UUID, eventIDs []uuid.UUID) (map[uuid.UUID]entities.EventJoinRequest, error) {
	out := map[uuid.UUID]entities.EventJoinRequest{}
	if len(eventIDs) == 0 {
		return out, nil
	}
	var rows []entities.EventJoinRequest
	err := r.db.WithContext(ctx).Raw(`
		SELECT DISTINCT ON (event_id) * FROM event_join_requests
		WHERE user_id = ? AND event_id IN ?
		ORDER BY event_id, created_at DESC`, userID, eventIDs).Scan(&rows).Error
	for _, row := range rows {
		out[row.EventID] = row
	}
	return out, err
}

func (r *eventRepository) CreateJoinRequest(ctx context.Context, request *entities.EventJoinRequest) (bool, error) {
	if request.ID == uuid.Nil {
		request.ID = uuid.New()
	}
	// One pending request per person: the partial unique index (its predicate
	// as a literal, which Postgres can match).
	res := r.db.WithContext(ctx).Omit("User").Clauses(clause.OnConflict{
		Columns:     []clause.Column{{Name: "event_id"}, {Name: "user_id"}},
		TargetWhere: clause.Where{Exprs: []clause.Expression{clause.Expr{SQL: "status = 'pending'"}}},
		DoNothing:   true,
	}).Create(request)
	return res.RowsAffected > 0, res.Error
}

func (r *eventRepository) CancelJoinRequest(ctx context.Context, eventID, userID uuid.UUID, at time.Time) (bool, error) {
	res := r.db.WithContext(ctx).Model(&entities.EventJoinRequest{}).
		Where("event_id = ? AND user_id = ? AND status = ?", eventID, userID, entities.EventRequestPending).
		Updates(map[string]any{"status": entities.EventRequestCancelled, "decided_at": at})
	return res.RowsAffected > 0, res.Error
}

func (r *eventRepository) ListJoinRequests(ctx context.Context, filter repository.JoinRequestFilter) ([]repository.JoinRequestRow, int64, error) {
	where := `q.event_id = @event AND q.status = 'pending' AND u.deleted_at IS NULL AND u.status = 'active'`
	args := map[string]any{"event": filter.EventID}
	if s := strings.TrimPrefix(strings.TrimSpace(filter.Search), "@"); s != "" {
		where += ` AND (u.full_name ILIKE @search OR u.username ILIKE @search)`
		args["search"] = "%" + escapeLike(s) + "%"
	}
	// An age bound is a date-of-birth bound on today's date.
	if filter.MinAge > 0 {
		where += ` AND u.date_of_birth <= @born_by`
		args["born_by"] = filter.Today.AddDate(-filter.MinAge, 0, 0)
	}
	if filter.MaxAge > 0 {
		where += ` AND u.date_of_birth > @born_after`
		args["born_after"] = filter.Today.AddDate(-(filter.MaxAge + 1), 0, 0)
	}
	if filter.GenderID != nil {
		where += ` AND u.gender_id = @gender`
		args["gender"] = *filter.GenderID
	}
	from := `
		FROM event_join_requests q
		JOIN users u ON u.id = q.user_id
		LEFT JOIN master_genders g ON g.id = u.gender_id
		WHERE ` + where

	db := r.db.WithContext(ctx)
	var total int64
	if err := db.Raw("SELECT count(*)"+from, args).Scan(&total).Error; err != nil {
		return nil, 0, err
	}
	page := filter.Page.Normalize()
	args["limit"], args["offset"] = page.Size, page.Offset()
	var rows []repository.JoinRequestRow
	err := db.Raw(`
		SELECT q.id, q.created_at, q.via, u.id AS user_id, u.entity_id, COALESCE(u.full_name, '') AS name, u.username,
		       u.date_of_birth, u.verified_at, COALESCE(g.name, '') AS gender_name, COALESCE(g.icon, '') AS gender_icon`+from+`
		ORDER BY q.created_at, q.id
		LIMIT @limit OFFSET @offset`, args).Scan(&rows).Error
	if err != nil || len(rows) == 0 {
		return rows, total, err
	}
	userIDs := make([]uuid.UUID, len(rows))
	for i := range rows {
		userIDs[i] = rows[i].UserID
	}
	var photos []entities.Photo
	if err := db.Preload("Media").Where("user_id IN ? AND is_main", userIDs).Find(&photos).Error; err != nil {
		return nil, 0, err
	}
	byUser := map[uuid.UUID]*entities.Media{}
	for i := range photos {
		byUser[photos[i].UserID] = photos[i].Media
	}
	for i := range rows {
		rows[i].Photo = byUser[rows[i].UserID]
	}
	return rows, total, nil
}

func (r *eventRepository) CountPendingJoinRequests(ctx context.Context, eventID uuid.UUID) (int64, error) {
	var n int64
	err := r.db.WithContext(ctx).Model(&entities.EventJoinRequest{}).
		Where("event_id = ? AND status = ?", eventID, entities.EventRequestPending).Count(&n).Error
	return n, err
}

func (r *eventRepository) DecideJoinRequests(ctx context.Context, eventID uuid.UUID, requestIDs []uuid.UUID, approve bool, byUser uuid.UUID, at time.Time) (repository.JoinDecision, error) {
	var out repository.JoinDecision
	if len(requestIDs) == 0 {
		return out, nil
	}
	err := r.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var requests []entities.EventJoinRequest
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Preload("User").
			Where("event_id = ? AND id IN ? AND status = ?", eventID, requestIDs, entities.EventRequestPending).
			Order("created_at, id").Find(&requests).Error; err != nil {
			return err
		}
		decided := func(q *entities.EventJoinRequest, status entities.EventJoinRequestStatus) error {
			return tx.Model(q).Updates(map[string]any{"status": status, "decided_at": at, "decided_by_user_id": byUser}).Error
		}
		for i := range requests {
			q := &requests[i]
			if !approve {
				if err := decided(q, entities.EventRequestRejected); err != nil {
					return err
				}
				out.Rejected = append(out.Rejected, q.UserID)
				continue
			}
			if q.User == nil || q.User.DeletedAt != nil {
				continue
			}
			outcome, err := addParticipant(tx, eventID, q.UserID, q.User.EntityID, at, nil, &q.ID)
			if err != nil {
				return err
			}
			switch outcome {
			case repository.Joined, repository.JoinAlreadyMember:
				if err := decided(q, entities.EventRequestApproved); err != nil {
					return err
				}
				if outcome == repository.Joined {
					out.Approved = append(out.Approved, q.UserID)
				}
			case repository.JoinEventFull:
				out.Full++
			}
		}
		return nil
	})
	return out, err
}
