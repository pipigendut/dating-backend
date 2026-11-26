package services

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type SwipeService interface {
	GetSwipeUserCandidates(ctx context.Context, userID uuid.UUID, filter SwipeFilter, limit int) ([]SwipeCandidate, error)
	GetSwipeGroupCandidates(ctx context.Context, userID uuid.UUID, filter SwipeFilter, limit int) ([]SwipeCandidate, error)
	CreateSwipe(ctx context.Context, swiperUserID, swiperEntityID, swipedEntityID uuid.UUID, direction entities.SwipeDirection) (*entities.Match, *entities.Entity, error)
	GetIncomingLikes(ctx context.Context, userID uuid.UUID, limit, offset int) ([]IncomingLike, error)
	GetLikesSent(ctx context.Context, userID uuid.UUID, limit, offset int) ([]SentLike, error)
	DeleteMatch(ctx context.Context, userID, swiperEntityID, targetEntityID uuid.UUID) error
	GetLikesSummary(ctx context.Context, userID uuid.UUID) (*LikesSummary, error)
	Unlike(ctx context.Context, userID, swiperEntityID, targetEntityID uuid.UUID) error
	// RewindSwipe takes back the swiper's most recent swipe when it was a
	// pass on swipedEntityID, so the card can be seen again. Likes
	// and crushes are never taken back. Subscribers with the rewind feature only.
	RewindSwipe(ctx context.Context, userID, swiperEntityID, swipedEntityID uuid.UUID) error
}

// FeatureUnlimitedLikes is the plan feature that lifts max_limit_likes_free.
const FeatureUnlimitedLikes = "unlimited_likes"

// FeatureRewind is the plan feature that allows rewinding a pass.
const FeatureRewind = "rewind"

type SwipeFilter struct {
	SwiperEntityID    uuid.UUID
	Distance          *int
	MinAge            *int
	MaxAge            *int
	Genders           []uuid.UUID
	Interests         []uuid.UUID
	RelationshipTypes []uuid.UUID
	Latitude          *float64
	Longitude         *float64
	MinHeight         *int
	MaxHeight         *int
	EntityType        *entities.EntityType // nil = all, "user" or "group"
}

// SwipeCandidate holds an entity enriched with either User or Group data.
type SwipeCandidate struct {
	Entity entities.Entity
	User   *entities.User  `json:"user,omitempty"`
	Group  *entities.Group `json:"group,omitempty"`
}

type LikesSummary struct {
	Count int
	// LastPhoto is the main profile photo of the most recent liker, if any.
	LastPhoto *entities.Media
}

type swipeService struct {
	db           *gorm.DB
	config       ConfigService
	chat         ChatService
	subscription SubscriptionService
	notify       NotificationService
	swipeRepo    repository.SwipeRepository
	userRepo     repository.UserRepository
	entityRepo   repository.EntityRepository
	groupRepo    repository.GroupRepository
}

func NewSwipeService(
	db *gorm.DB,
	config ConfigService,
	chat ChatService,
	subscription SubscriptionService,
	notify NotificationService,
	swipeRepo repository.SwipeRepository,
	userRepo repository.UserRepository,
	entityRepo repository.EntityRepository,
	groupRepo repository.GroupRepository,
) SwipeService {
	return &swipeService{
		db:           db,
		config:       config,
		chat:         chat,
		subscription: subscription,
		notify:       notify,
		swipeRepo:    swipeRepo,
		userRepo:     userRepo,
		entityRepo:   entityRepo,
		groupRepo:    groupRepo,
	}
}

// withRanking fills the ranking configs into a candidate query: the bonus of
// premium and boosted profiles and of those who sent the swiper a crush, and
// how much the score weighs against chance. They are numbers read from the
// configs and the swiper's id, never user input.
func (s *swipeService) withRanking(query string, swiperEntityID uuid.UUID) string {
	num := func(key string, def float64) string {
		return strconv.FormatFloat(s.config.GetFloat(key, def), 'f', -1, 64)
	}
	return strings.NewReplacer(
		"{{premium_score}}", num("premium_score", 50),
		"{{boost_score}}", num("boost_score", 200),
		"{{score_weight}}", num("score_weight", 0.7),
		"{{random_weight}}", num("random_weight", 0.3),
		"{{crush_score_bonus}}", num("crush_score_bonus", 500),
		"{{swiper_entity}}", swiperEntityID.String(),
	).Replace(query)
}

// GetSwipeUserCandidates returns only User-type candidates for a user swiper.
// Clean implementation without any group-swiper logic.
func (s *swipeService) GetSwipeUserCandidates(ctx context.Context, userID uuid.UUID, filter SwipeFilter, limit int) ([]SwipeCandidate, error) {
	if filter.SwiperEntityID == uuid.Nil {
		return nil, errors.New("swiper_entity_id is required")
	}

	// 1. Configs
	cooldownBoost := s.config.GetFloat("swipe_impression_cooldown_boost", 3.0)
	cooldownPremium := s.config.GetFloat("swipe_impression_cooldown_premium", 10.0)
	cooldownFree := s.config.GetFloat("swipe_impression_cooldown_free", 60.0)
	recycleMinutes := s.config.GetFloat("pass_recycle_minutes", 4320.0)

	// 2. Get swiper user
	var swiperUser entities.User
	if err := s.db.WithContext(ctx).Preload("InterestedGenders").First(&swiperUser, "entity_id = ?", filter.SwiperEntityID).Error; err != nil {
		return nil, err
	}

	// 3. Build location params
	lat := 0.0
	lng := 0.0
	if filter.Latitude != nil {
		lat = *filter.Latitude
	} else if swiperUser.Latitude != nil {
		lat = *swiperUser.Latitude
	}
	if filter.Longitude != nil {
		lng = *filter.Longitude
	} else if swiperUser.Longitude != nil {
		lng = *swiperUser.Longitude
	}

	distLimit := 50
	if filter.Distance != nil {
		distLimit = *filter.Distance
	}

	// 4. Auto gender matching
	if len(filter.Genders) == 0 {
		for _, g := range swiperUser.InterestedGenders {
			filter.Genders = append(filter.Genders, g.ID)
		}
	}

	query := `
		WITH recent_impressions AS (
			SELECT shown_entity_id, MAX(shown_at) as last_shown
			FROM entity_impressions
			WHERE viewer_entity_id = ?
			GROUP BY shown_entity_id
		),
		recent_unmatches AS (
			SELECT target_entity_id, id 
			FROM entity_unmatches
			WHERE swiper_entity_id = ?
		),
		candidate_entities AS (
			SELECT 
				e.id,
				(
					GREATEST(0, 100 - EXTRACT(EPOCH FROM (NOW() - COALESCE(u.last_active_at, e.updated_at)))/3600) +
					CASE WHEN u.is_premium = true THEN {{premium_score}} ELSE 0 END +
					CASE WHEN EXISTS (SELECT 1 FROM entity_boosts eb WHERE eb.entity_id = e.id AND eb.expires_at > NOW()) THEN {{boost_score}} ELSE 0 END -
					CASE WHEN ru.id IS NOT NULL THEN 1000 ELSE 0 END +
					-- They sent the swiper a crush: show them early.
					CASE WHEN EXISTS (SELECT 1 FROM swipes cs WHERE cs.swiper_entity_id = e.id
						AND cs.swiped_entity_id = '{{swiper_entity}}' AND cs.direction = 'CRUSH') THEN {{crush_score_bonus}} ELSE 0 END
				) as raw_score,
				ri.last_shown
			FROM entities e
			JOIN users u ON (e.type = 'user' AND u.entity_id = e.id AND u.deleted_at IS NULL AND u.status = 'active')
			LEFT JOIN recent_impressions ri ON ri.shown_entity_id = e.id
			LEFT JOIN recent_unmatches ru ON ru.target_entity_id = e.id
			WHERE e.id != ?
			AND e.type = 'user'
			AND u.id != ?
			AND NOT EXISTS (
				SELECT 1 FROM swipes s 
				WHERE s.swiper_entity_id = ? 
				AND s.swiped_entity_id = e.id 
				AND (
					(s.direction IN ('LIKE', 'CRUSH') AND s.updated_at > NOW() - CAST(? AS FLOAT) * INTERVAL '1 hour') 
					OR (s.direction = 'PASS' AND s.updated_at > NOW() - CAST(? AS FLOAT) * INTERVAL '1 minute')
				)
			)
			AND NOT EXISTS (
				SELECT 1 FROM matches m
				WHERE (m.entity1_id = ? AND m.entity2_id = e.id)
				   OR (m.entity1_id = e.id AND m.entity2_id = ?)
			)
			-- Blocked either way, including through a group member.
			AND NOT EXISTS (SELECT 1 FROM blocked_entity_ids(?) b WHERE b.entity_id = e.id)
	`

	args := []interface{}{
		filter.SwiperEntityID,                    // recent_impressions
		filter.SwiperEntityID,                    // recent_unmatches
		filter.SwiperEntityID,                    // e.id != swiper
		swiperUser.ID,                            // u.id != swiper user
		filter.SwiperEntityID,                    // NOT EXISTS swipe
		s.config.GetInt("like_expiry_hours", 72), // like expiry
		recycleMinutes,                           // recycle duration
		filter.SwiperEntityID,                    // NOT EXISTS matches side 1
		filter.SwiperEntityID,                    // NOT EXISTS matches side 2
		filter.SwiperEntityID,                    // blocked_entity_ids
	}

	// Location filter
	query += `
		AND (
			(6371 * acos(least(1.0, cos(radians(?)) * cos(radians(u.latitude)) * cos(radians(u.longitude) - radians(?)) + sin(radians(?)) * sin(radians(u.latitude))))) <= ?
		)
	`
	args = append(args, lat, lng, lat, distLimit)

	// Profile filters
	if filter.MinAge != nil {
		query += " AND u.age >= ? "
		args = append(args, *filter.MinAge)
	}
	if filter.MaxAge != nil {
		query += " AND u.age <= ? "
		args = append(args, *filter.MaxAge)
	}
	if len(filter.Genders) > 0 {
		query += " AND u.gender_id IN (?) "
		args = append(args, filter.Genders)
	}
	if filter.MinHeight != nil {
		query += " AND u.height_cm >= ? "
		args = append(args, *filter.MinHeight)
	}
	if filter.MaxHeight != nil {
		query += " AND u.height_cm <= ? "
		args = append(args, *filter.MaxHeight)
	}
	if len(filter.RelationshipTypes) > 0 {
		query += " AND u.relationship_type_id IN (?) "
		args = append(args, filter.RelationshipTypes)
	}
	if len(filter.Interests) > 0 {
		query += " AND EXISTS (SELECT 1 FROM user_interests ui WHERE ui.user_id = u.id AND ui.interest_id IN (?)) "
		args = append(args, filter.Interests)
	}

	// Impression cooldown
	query += `
		AND (
			ri.last_shown IS NULL OR 
			NOW() - ri.last_shown > (
				CASE 
					WHEN EXISTS (SELECT 1 FROM entity_boosts eb WHERE eb.entity_id = e.id AND eb.expires_at > NOW()) THEN CAST(? AS FLOAT) * INTERVAL '1 minute'
					WHEN u.is_premium = true THEN CAST(? AS FLOAT) * INTERVAL '1 minute'
					ELSE CAST(? AS FLOAT) * INTERVAL '1 minute'
				END
			)
		)
	`
	args = append(args, cooldownBoost, cooldownPremium, cooldownFree)

	query += `
		)
		SELECT id FROM candidate_entities
		ORDER BY (raw_score * {{score_weight}}) + (RANDOM() * 100 * {{random_weight}}) DESC
		LIMIT ?
	`
	args = append(args, limit)

	var resultIDs []uuid.UUID
	if err := s.db.WithContext(ctx).Raw(s.withRanking(query, filter.SwiperEntityID), args...).Scan(&resultIDs).Error; err != nil {
		return nil, err
	}

	// Record impressions
	if len(resultIDs) > 0 {
		impressions := make([]entities.EntityImpression, 0, len(resultIDs))
		for _, id := range resultIDs {
			impressions = append(impressions, entities.EntityImpression{
				ViewerEntityID: filter.SwiperEntityID,
				ShownEntityID:  id,
				ShownAt:        time.Now(),
			})
		}
		s.db.WithContext(ctx).Create(&impressions)
	}

	// Fetch and enrich with user data
	candidates := make([]SwipeCandidate, 0, len(resultIDs))
	for _, id := range resultIDs {
		var ent entities.Entity
		if err := s.db.WithContext(ctx).First(&ent, "id = ?", id).Error; err != nil {
			continue
		}
		candidate := SwipeCandidate{Entity: ent}
		var u entities.User
		err := s.db.WithContext(ctx).
			Preload("Photos", func(db *gorm.DB) *gorm.DB { return db.Order("is_main DESC, created_at ASC") }).
			Preload("Photos.Media").
			Preload("Gender").
			Preload("RelationshipType").
			Preload("InterestedGenders").
			Preload("Interests").
			Preload("Languages").
			Preload("Subscriptions", "is_active = ?", true).
			Preload("Subscriptions.Plan").
			Preload("Consumables").
			First(&u, "entity_id = ?", ent.ID).Error
		if err == nil {
			candidate.User = &u
		}
		candidates = append(candidates, candidate)
	}

	return candidates, nil
}

// GetSwipeGroupCandidates returns candidates (users and/or groups) for a group swiper.
// Includes full group-member exclusion logic.
func (s *swipeService) GetSwipeGroupCandidates(ctx context.Context, userID uuid.UUID, filter SwipeFilter, limit int) ([]SwipeCandidate, error) {
	if filter.SwiperEntityID == uuid.Nil {
		return nil, errors.New("swiper_entity_id is required")
	}

	// 1. Configs
	cooldownBoost := s.config.GetFloat("swipe_impression_cooldown_boost", 3.0)
	cooldownPremium := s.config.GetFloat("swipe_impression_cooldown_premium", 10.0)
	cooldownFree := s.config.GetFloat("swipe_impression_cooldown_free", 60.0)
	recycleMinutes := s.config.GetFloat("pass_recycle_minutes", 4320.0)

	// 2. Get group swiper and all member user IDs
	var g entities.Group
	if err := s.db.WithContext(ctx).First(&g, "entity_id = ?", filter.SwiperEntityID).Error; err != nil {
		return nil, errors.New("group not found for swiper entity")
	}

	var swiperUser entities.User
	if err := s.db.WithContext(ctx).Preload("InterestedGenders").First(&swiperUser, "id = ?", g.CreatedBy).Error; err != nil {
		return nil, err
	}

	var swiperUserIDs []uuid.UUID
	var members []entities.GroupMember
	s.db.WithContext(ctx).Where("group_id = ?", g.ID).Find(&members)
	for _, m := range members {
		swiperUserIDs = append(swiperUserIDs, m.UserID)
	}

	// 3. Location params
	lat := 0.0
	lng := 0.0
	if filter.Latitude != nil {
		lat = *filter.Latitude
	} else if swiperUser.Latitude != nil {
		lat = *swiperUser.Latitude
	}
	if filter.Longitude != nil {
		lng = *filter.Longitude
	} else if swiperUser.Longitude != nil {
		lng = *swiperUser.Longitude
	}

	distLimit := 50
	if filter.Distance != nil {
		distLimit = *filter.Distance
	}

	// 4. Auto gender matching from group owner
	if len(filter.Genders) == 0 {
		for _, gi := range swiperUser.InterestedGenders {
			filter.Genders = append(filter.Genders, gi.ID)
		}
	}

	query := `
		WITH recent_impressions AS (
			SELECT shown_entity_id, MAX(shown_at) as last_shown
			FROM entity_impressions
			WHERE viewer_entity_id = ?
			GROUP BY shown_entity_id
		),
		recent_unmatches AS (
			SELECT target_entity_id, id 
			FROM entity_unmatches
			WHERE swiper_entity_id = ?
		),
		candidate_entities AS (
			SELECT 
				e.id,
				(
					GREATEST(0, 100 - EXTRACT(EPOCH FROM (NOW() - COALESCE(u.last_active_at, uo.last_active_at, e.updated_at)))/3600) +
					CASE WHEN (u.is_premium = true OR uo.is_premium = true) THEN {{premium_score}} ELSE 0 END +
					CASE WHEN EXISTS (SELECT 1 FROM entity_boosts eb WHERE eb.entity_id = e.id AND eb.expires_at > NOW()) THEN {{boost_score}} ELSE 0 END -
					CASE WHEN ru.id IS NOT NULL THEN 1000 ELSE 0 END +
					-- They sent the swiper a crush: show them early.
					CASE WHEN EXISTS (SELECT 1 FROM swipes cs WHERE cs.swiper_entity_id = e.id
						AND cs.swiped_entity_id = '{{swiper_entity}}' AND cs.direction = 'CRUSH') THEN {{crush_score_bonus}} ELSE 0 END
				) as raw_score,
				ri.last_shown
			FROM entities e
			LEFT JOIN users u ON (e.type = 'user' AND u.entity_id = e.id AND u.deleted_at IS NULL)
			LEFT JOIN groups gr ON (e.type = 'group' AND gr.entity_id = e.id)
			LEFT JOIN users uo ON (e.type = 'group' AND uo.id = gr.created_by AND uo.deleted_at IS NULL)
			LEFT JOIN recent_impressions ri ON ri.shown_entity_id = e.id
			LEFT JOIN recent_unmatches ru ON ru.target_entity_id = e.id
			WHERE e.id != ?
			AND (
				(e.type = 'user' AND u.status = 'active') OR 
				(e.type = 'group' AND uo.id IS NOT NULL)
			)
			AND NOT EXISTS (
				SELECT 1 FROM swipes s 
				WHERE s.swiper_entity_id = ? 
				AND s.swiped_entity_id = e.id 
				AND (
					(s.direction IN ('LIKE', 'CRUSH') AND s.updated_at > NOW() - CAST(? AS FLOAT) * INTERVAL '1 hour') 
					OR (s.direction = 'PASS' AND s.updated_at > NOW() - CAST(? AS FLOAT) * INTERVAL '1 minute')
				)
			)
			AND NOT EXISTS (
				SELECT 1 FROM matches m
				WHERE (m.entity1_id = ? AND m.entity2_id = e.id)
				   OR (m.entity1_id = e.id AND m.entity2_id = ?)
			)
			-- Blocked either way, including through a group member.
			AND NOT EXISTS (SELECT 1 FROM blocked_entity_ids(?) b WHERE b.entity_id = e.id)
	`

	args := []interface{}{
		filter.SwiperEntityID,
		filter.SwiperEntityID,
		filter.SwiperEntityID,
		filter.SwiperEntityID,
		s.config.GetInt("like_expiry_hours", 72),
		recycleMinutes,
		filter.SwiperEntityID,
		filter.SwiperEntityID,
		filter.SwiperEntityID, // blocked_entity_ids
	}

	// Exclude group members from user results and exclude own group from group results
	if len(swiperUserIDs) > 0 {
		query += " AND NOT (e.type = 'user' AND u.id IN (?)) "
		args = append(args, swiperUserIDs)
		query += " AND NOT (e.type = 'group' AND e.id IN (SELECT gr2.entity_id FROM groups gr2 JOIN group_members gm ON gm.group_id = gr2.id WHERE gm.user_id IN (?))) "
		args = append(args, swiperUserIDs)
	}

	// Explicit entity type filter (e.g. only show 'group' if specified)
	if filter.EntityType != nil {
		query += " AND e.type = ? "
		args = append(args, *filter.EntityType)
	}

	// Location filter
	query += `
		AND (
			(6371 * acos(least(1.0, cos(radians(?)) * cos(radians(COALESCE(u.latitude, uo.latitude))) * cos(radians(COALESCE(u.longitude, uo.longitude)) - radians(?)) + sin(radians(?)) * sin(radians(COALESCE(u.latitude, uo.latitude)))))) <= ?
		)
	`
	args = append(args, lat, lng, lat, distLimit)

	// Profile filters
	if filter.MinAge != nil {
		query += " AND COALESCE(u.age, uo.age) >= ? "
		args = append(args, *filter.MinAge)
	}
	if filter.MaxAge != nil {
		query += " AND COALESCE(u.age, uo.age) <= ? "
		args = append(args, *filter.MaxAge)
	}
	if len(filter.Genders) > 0 {
		query += " AND COALESCE(u.gender_id, uo.gender_id) IN (?) "
		args = append(args, filter.Genders)
	}
	if filter.MinHeight != nil {
		query += " AND COALESCE(u.height_cm, uo.height_cm) >= ? "
		args = append(args, *filter.MinHeight)
	}
	if filter.MaxHeight != nil {
		query += " AND COALESCE(u.height_cm, uo.height_cm) <= ? "
		args = append(args, *filter.MaxHeight)
	}
	if len(filter.RelationshipTypes) > 0 {
		query += " AND COALESCE(u.relationship_type_id, uo.relationship_type_id) IN (?) "
		args = append(args, filter.RelationshipTypes)
	}
	if len(filter.Interests) > 0 {
		query += " AND EXISTS (SELECT 1 FROM user_interests ui WHERE ui.user_id = COALESCE(u.id, uo.id) AND ui.interest_id IN (?)) "
		args = append(args, filter.Interests)
	}

	// Impression cooldown
	query += `
		AND (
			ri.last_shown IS NULL OR 
			NOW() - ri.last_shown > (
				CASE 
					WHEN EXISTS (SELECT 1 FROM entity_boosts eb WHERE eb.entity_id = e.id AND eb.expires_at > NOW()) THEN CAST(? AS FLOAT) * INTERVAL '1 minute'
					WHEN u.is_premium = true THEN CAST(? AS FLOAT) * INTERVAL '1 minute'
					ELSE CAST(? AS FLOAT) * INTERVAL '1 minute'
				END
			)
		)
	`
	args = append(args, cooldownBoost, cooldownPremium, cooldownFree)

	query += `
		)
		SELECT id FROM candidate_entities
		ORDER BY (raw_score * {{score_weight}}) + (RANDOM() * 100 * {{random_weight}}) DESC
		LIMIT ?
	`
	args = append(args, limit)

	var resultIDs []uuid.UUID
	if err := s.db.WithContext(ctx).Raw(s.withRanking(query, filter.SwiperEntityID), args...).Scan(&resultIDs).Error; err != nil {
		return nil, err
	}

	// Record impressions
	if len(resultIDs) > 0 {
		impressions := make([]entities.EntityImpression, 0, len(resultIDs))
		for _, id := range resultIDs {
			impressions = append(impressions, entities.EntityImpression{
				ViewerEntityID: filter.SwiperEntityID,
				ShownEntityID:  id,
				ShownAt:        time.Now(),
			})
		}
		s.db.WithContext(ctx).Create(&impressions)
	}

	// Fetch full entity details
	var entitiesRes []entities.Entity
	if len(resultIDs) > 0 {
		if err := s.db.WithContext(ctx).Where("id IN ?", resultIDs).Find(&entitiesRes).Error; err != nil {
			return nil, err
		}
	}

	idMap := make(map[uuid.UUID]entities.Entity)
	for _, ent := range entitiesRes {
		idMap[ent.ID] = ent
	}

	candidates := make([]SwipeCandidate, 0, len(resultIDs))
	for _, id := range resultIDs {
		ent, ok := idMap[id]
		if !ok {
			continue
		}
		candidate := SwipeCandidate{Entity: ent}

		switch ent.Type {
		case entities.EntityTypeUser:
			var u entities.User
			err := s.db.WithContext(ctx).
				Preload("Photos", func(db *gorm.DB) *gorm.DB { return db.Order("is_main DESC, created_at ASC") }).
				Preload("Photos.Media").
				Preload("Gender").
				Preload("RelationshipType").
				Preload("InterestedGenders").
				Preload("Interests").
				Preload("Languages").
				Preload("Subscriptions", "is_active = ?", true).
				Preload("Subscriptions.Plan").
				Preload("Consumables").
				First(&u, "entity_id = ?", ent.ID).Error
			if err == nil {
				candidate.User = &u
			}

		case entities.EntityTypeGroup:
			var grp entities.Group
			err := s.db.WithContext(ctx).
				Preload("Members").
				Preload("Members.User").
				Preload("Members.User.Gender").
				Preload("Members.User.RelationshipType").
				Preload("Members.User.InterestedGenders").
				Preload("Members.User.Interests").
				Preload("Members.User.Languages").
				Preload("Members.User.Photos", func(db *gorm.DB) *gorm.DB { return db.Order("is_main DESC, created_at ASC") }).
				Preload("Members.User.Photos.Media").
				First(&grp, "entity_id = ?", ent.ID).Error
			if err == nil {
				candidate.Group = &grp
			}
		}

		candidates = append(candidates, candidate)
	}

	return candidates, nil
}

func (s *swipeService) CreateSwipe(ctx context.Context, swiperUserID, swiperEntityID, swipedEntityID uuid.UUID, direction entities.SwipeDirection) (*entities.Match, *entities.Entity, error) {
	// 1. Verify user has permission to swipe as this entity
	var swiperEnt entities.Entity
	if err := s.db.WithContext(ctx).First(&swiperEnt, "id = ?", swiperEntityID).Error; err != nil {
		return nil, nil, err
	}

	if swiperEnt.Type == entities.EntityTypeUser {
		var u entities.User
		if err := s.db.WithContext(ctx).First(&u, "entity_id = ?", swiperEntityID).Error; err != nil || u.ID != swiperUserID {
			return nil, nil, ErrNotEntityOwner
		}
	} else {
		var count int64
		if err := s.db.WithContext(ctx).Table("group_members").
			Joins("JOIN groups g ON g.id = group_members.group_id").
			Where("g.entity_id = ? AND group_members.user_id = ?", swiperEntityID, swiperUserID).
			Count(&count).Error; err != nil {
			return nil, nil, err
		}
		if count == 0 {
			return nil, nil, ErrNotEntityOwner
		}
	}

	// The two sides blocked each other: treat the target as gone.
	var blocked bool
	if err := s.db.WithContext(ctx).Raw("SELECT entities_blocked(?, ?)", swiperEntityID, swipedEntityID).Scan(&blocked).Error; err != nil {
		return nil, nil, err
	}
	if blocked {
		return nil, nil, ErrEntityNotFound
	}

	// Likes per day are limited unless the plan has unlimited likes.
	likeLimit := 0
	if direction == entities.SwipeDirectionLike {
		unlimited, _, err := s.subscription.HasFeature(ctx, swiperUserID, FeatureUnlimitedLikes)
		if err != nil {
			return nil, nil, err
		}
		if !unlimited {
			likeLimit = s.config.GetInt("max_limit_likes_free", 50)
		}
	}

	var match *entities.Match
	var matchedEntity *entities.Entity

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 2. Fetch User to check status and swipe limits (Inside transaction for atomicity)
		var user entities.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", swiperUserID).Error; err != nil {
			return err
		}

		// 3. Update User stats and limits
		now := time.Now()
		// Reset the daily swipe count on a new day. last_active_at cannot
		// tell: signing in and token refreshes move it too.
		today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		if user.SwipeCountDate == nil || user.SwipeCountDate.Format(time.DateOnly) != today.Format(time.DateOnly) {
			user.SwipeCountToday = 0
			user.SwipeCountDate = &today
		}
		user.LastActiveAt = now

		if direction == entities.SwipeDirectionCrush {
			// Handle CRUSH balance
			success, err := s.subscription.UseConsumable(ctx, swiperUserID, "crush")
			if err != nil {
				return err
			}
			if !success {
				return ErrInsufficientCrushBalance
			}
		} else if !user.IsPremium {
			// Handle Daily Swipe Limit for Free Users
			maxFreeSwipes := 10
			if s.config != nil {
				maxFreeSwipes = s.config.GetInt("max_free_swipes_per_day", 10)
			}
			if user.SwipeCountToday >= maxFreeSwipes {
				return ErrDailySwipeLimitReached
			}
			user.SwipeCountToday++
		}

		// The user row is locked, so two likes at once cannot both pass.
		if likeLimit > 0 {
			var likedToday int64
			if err := tx.Model(&entities.Swipe{}).
				Where("swiper_entity_id = ? AND swiped_entity_id <> ? AND direction = ? AND updated_at >= ?",
					swiperEntityID, swipedEntityID, entities.SwipeDirectionLike, today).
				Count(&likedToday).Error; err != nil {
				return err
			}
			if likedToday >= int64(likeLimit) {
				return ErrDailyLikeLimitReached
			}
		}

		if err := tx.Save(&user).Error; err != nil {
			return err
		}

		// 4. Insert Swipe
		isBoosted, _, _ := s.subscription.IsBoosted(ctx, swipedEntityID)
		swipe := entities.Swipe{
			SwiperEntityID: swiperEntityID,
			SwipedEntityID: swipedEntityID,
			Direction:      direction,
			IsBoosted:      isBoosted,
		}

		if err := tx.Clauses(clause.OnConflict{
			Columns: []clause.Column{{Name: "swiper_entity_id"}, {Name: "swiped_entity_id"}},
			DoUpdates: clause.Assignments(map[string]interface{}{
				"direction":              direction,
				"updated_at":             now,
				"is_boosted":             isBoosted,
				"cleared_like_direction": nil,
				"cleared_like_at":        nil,
			}),
		}).Create(&swipe).Error; err != nil {
			return err
		}

		// 3. Check for mutual match
		switch direction {
		case entities.SwipeDirectionLike, entities.SwipeDirectionCrush:
			var reverseSwipe entities.Swipe
			err := tx.Where("swiper_entity_id = ? AND swiped_entity_id = ? AND direction IN ?",
				swipedEntityID, swiperEntityID, []entities.SwipeDirection{entities.SwipeDirectionLike, entities.SwipeDirectionCrush}).
				First(&reverseSwipe).Error

			if err == nil {
				// MATCH OCCURS
				id1, id2 := swiperEntityID, swipedEntityID
				if id1.String() > id2.String() {
					id1, id2 = swipedEntityID, swiperEntityID
				}

				newMatch := entities.Match{
					Entity1ID: id1,
					Entity2ID: id2,
				}
				if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&newMatch).Error; err != nil {
					return err
				}
				match = &newMatch

				// 4. Create Conversation
				convType := entities.ConversationTypeDirect
				var ent1, ent2 entities.Entity
				if err := tx.First(&ent1, "id = ?", id1).Error; err != nil {
					return err
				}
				if err := tx.First(&ent2, "id = ?", id2).Error; err != nil {
					return err
				}
				if ent1.Type == entities.EntityTypeGroup || ent2.Type == entities.EntityTypeGroup {
					convType = entities.ConversationTypeGroup
				}

				conv := entities.Conversation{
					Type:     convType,
					EntityID: &newMatch.ID,
				}
				if err := tx.Create(&conv).Error; err != nil {
					return err
				}

				// Add Participants
				var participants []entities.ConversationParticipant

				addEntityParticipants := func(entityID uuid.UUID) error {
					var ent entities.Entity
					if err := tx.First(&ent, "id = ?", entityID).Error; err != nil {
						return err
					}
					if ent.Type == entities.EntityTypeUser {
						var u entities.User
						if err := tx.First(&u, "entity_id = ?", entityID).Error; err != nil {
							return err
						}
						participants = append(participants, entities.ConversationParticipant{
							ConversationID: conv.ID,
							UserID:         u.ID,
						})
					} else {
						var members []entities.GroupMember
						if err := tx.Joins("JOIN groups g ON g.id = group_members.group_id").
							Where("g.entity_id = ?", entityID).
							Find(&members).Error; err != nil {
							return err
						}
						for _, m := range members {
							participants = append(participants, entities.ConversationParticipant{
								ConversationID: conv.ID,
								UserID:         m.UserID,
							})
						}
					}
					return nil
				}

				if err := addEntityParticipants(id1); err != nil {
					return err
				}
				if err := addEntityParticipants(id2); err != nil {
					return err
				}

				if len(participants) > 0 {
					if err := tx.Create(&participants).Error; err != nil {
						return err
					}
				}

				// Fetch matched entity for response with preloaded data
				var targetEnt entities.Entity
				if err := tx.First(&targetEnt, "id = ?", swipedEntityID).Error; err == nil {
					switch targetEnt.Type {
					case entities.EntityTypeUser:
						var u entities.User
						if err := tx.Preload("Gender").
							Preload("RelationshipType").
							Preload("InterestedGenders").
							Preload("Interests").
							Preload("Languages").
							Preload("Photos").Preload("Photos.Media").
							Preload("Subscriptions.Plan").
							Preload("Consumables").
							First(&u, "entity_id = ?", targetEnt.ID).Error; err == nil {
							targetEnt.User = &u
						}
					case entities.EntityTypeGroup:
						var g entities.Group
						if err := tx.Preload("Members.User.Gender").
							Preload("Members.User.Photos").Preload("Members.User.Photos.Media").
							First(&g, "entity_id = ?", targetEnt.ID).Error; err == nil {
							targetEnt.Group = &g
						}
					}
					matchedEntity = &targetEnt
				}
			} else if err != gorm.ErrRecordNotFound {
				return err
			}
		case entities.SwipeDirectionPass:
			// If we pass, and they liked us, clear their like record
			// This effectively removes them from our 'Likes You' list.
			// The pass keeps what it cleared, so a rewind can restore it.
			var theirs entities.Swipe
			err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).
				Where("swiper_entity_id = ? AND swiped_entity_id = ? AND direction IN ?",
					swipedEntityID, swiperEntityID, []entities.SwipeDirection{entities.SwipeDirectionLike, entities.SwipeDirectionCrush}).
				First(&theirs).Error
			if err == nil {
				if err := tx.Delete(&theirs).Error; err != nil {
					return err
				}
				if err := tx.Model(&entities.Swipe{}).
					Where("swiper_entity_id = ? AND swiped_entity_id = ?", swiperEntityID, swipedEntityID).
					Updates(map[string]any{"cleared_like_direction": theirs.Direction, "cleared_like_at": theirs.CreatedAt}).Error; err != nil {
					return err
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
		}

		return nil
	})

	// Trigger notifications after successful transaction
	if err == nil {
		if match != nil {
			// Match occurred — notify both parties
			if s.notify != nil {
				_ = s.notify.TriggerMatchNotification(context.Background(), swiperEntityID, swipedEntityID, match.ID)
			}
		} else if direction == entities.SwipeDirectionLike || direction == entities.SwipeDirectionCrush {
			// No match yet — notify the swiped entity
			if s.notify != nil {
				isCrush := direction == entities.SwipeDirectionCrush
				// A like is told when it shows in their list; a crush at once.
				var after time.Duration
				if !isCrush {
					after = s.likeNotificationDelay(ctx, swipedEntityID)
				}
				_ = s.notify.TriggerLikeNotification(context.Background(), swiperEntityID, swipedEntityID, isCrush, after)
			}
		}
	}

	return match, matchedEntity, err
}

type IncomingLike struct {
	Entity         entities.Entity
	User           *entities.User
	Group          *entities.Group
	IsCrush        bool
	IsBoosted      bool
	CreatedAt      time.Time
	TargetEntityID uuid.UUID
}

func (s *swipeService) getUserEntityIDs(ctx context.Context, userID uuid.UUID) []uuid.UUID {
	var uuids []uuid.UUID

	var u entities.User
	if err := s.db.WithContext(ctx).First(&u, "id = ?", userID).Error; err == nil && u.EntityID != uuid.Nil {
		uuids = append(uuids, u.EntityID)
	}

	var members []entities.GroupMember
	if err := s.db.WithContext(ctx).Where("user_id = ?", userID).Find(&members).Error; err == nil {
		for _, m := range members {
			var g entities.Group
			if err := s.db.WithContext(ctx).First(&g, "id = ?", m.GroupID).Error; err == nil && g.EntityID != uuid.Nil {
				uuids = append(uuids, g.EntityID)
			}
		}
	}

	return uuids
}

// likeDelayMinutes is how old a like must be before userID sees it: a while
// for everyone (so a like cannot be traced to the profile just swiped), less
// for premium users. Crushes are never held back.
func (s *swipeService) likeDelayMinutes(ctx context.Context, userID uuid.UUID) int {
	var premium bool
	s.db.WithContext(ctx).Model(&entities.User{}).Select("is_premium").Where("id = ?", userID).Scan(&premium)
	if premium {
		return s.config.GetInt("incoming_like_delay_premium", 10)
	}
	return s.config.GetInt("incoming_like_delay_free", 60)
}

// likeNotificationDelay is when the target hears of a like: once it shows in
// their list. A user's own plan decides; a group gets the free delay (its
// members see it at different times, so the notice waits for the latest).
func (s *swipeService) likeNotificationDelay(ctx context.Context, targetEntityID uuid.UUID) time.Duration {
	var target entities.User
	if err := s.db.WithContext(ctx).Select("id").First(&target, "entity_id = ?", targetEntityID).Error; err == nil {
		return time.Duration(s.likeDelayMinutes(ctx, target.ID)) * time.Minute
	}
	return time.Duration(s.config.GetInt("incoming_like_delay_free", 60)) * time.Minute
}

func (s *swipeService) GetIncomingLikes(ctx context.Context, userID uuid.UUID, limit, offset int) ([]IncomingLike, error) {
	expiryHours := s.config.GetInt("like_expiry_hours", 72)
	entityIDs := s.getUserEntityIDs(ctx, userID)

	swipes, err := s.swipeRepo.GetLikesYou(ctx, entityIDs, limit, offset, expiryHours, s.likeDelayMinutes(ctx, userID))
	if err != nil {
		return nil, err
	}

	results := make([]IncomingLike, 0, len(swipes))
	for _, sw := range swipes {
		var ent entities.Entity
		if err := s.db.First(&ent, "id = ?", sw.SwiperEntityID).Error; err == nil {
			item := IncomingLike{
				Entity:         ent,
				IsCrush:        sw.Direction == entities.SwipeDirectionCrush,
				IsBoosted:      sw.IsBoosted,
				CreatedAt:      sw.CreatedAt,
				TargetEntityID: sw.SwipedEntityID,
			}

			switch ent.Type {
			case entities.EntityTypeUser:
				var u entities.User
				if err := s.db.Preload("Gender").Preload("RelationshipType").Preload("InterestedGenders").Preload("Interests").Preload("Photos").Preload("Photos.Media").
					First(&u, "entity_id = ?", ent.ID).Error; err == nil {
					item.User = &u
				}
			case entities.EntityTypeGroup:
				var g entities.Group
				if err := s.db.
					Preload("Members").
					Preload("Members.User").
					Preload("Members.User.Gender").
					Preload("Members.User.RelationshipType").
					Preload("Members.User.InterestedGenders").
					Preload("Members.User.Interests").
					Preload("Members.User.Languages").
					Preload("Members.User.Photos", func(db *gorm.DB) *gorm.DB { return db.Order("is_main DESC, created_at ASC") }).
					Preload("Members.User.Photos.Media").
					First(&g, "entity_id = ?", ent.ID).Error; err == nil {
					item.Group = &g
				}
			}
			results = append(results, item)
		}
	}

	return results, nil
}

type SentLike struct {
	Entity         entities.Entity
	User           *entities.User
	Group          *entities.Group
	IsCrush        bool
	IsBoosted      bool
	CreatedAt      time.Time
	ExpiresAt      time.Time
	SwiperEntityID uuid.UUID
}

func (s *swipeService) GetLikesSent(ctx context.Context, userID uuid.UUID, limit, offset int) ([]SentLike, error) {
	expiryHours := s.config.GetInt("like_expiry_hours", 72)
	entityIDs := s.getUserEntityIDs(ctx, userID)

	swipes, err := s.swipeRepo.GetLikesSent(ctx, entityIDs, limit, offset, expiryHours)
	if err != nil {
		return nil, err
	}

	results := make([]SentLike, 0, len(swipes))

	for _, sw := range swipes {
		var ent entities.Entity
		if err := s.db.First(&ent, "id = ?", sw.SwipedEntityID).Error; err == nil {
			item := SentLike{
				Entity:         ent,
				IsCrush:        sw.Direction == entities.SwipeDirectionCrush,
				IsBoosted:      sw.IsBoosted,
				CreatedAt:      sw.CreatedAt,
				ExpiresAt:      sw.UpdatedAt.Add(time.Duration(expiryHours) * time.Hour),
				SwiperEntityID: sw.SwiperEntityID,
			}

			switch ent.Type {
			case entities.EntityTypeUser:
				var u entities.User
				if err := s.db.Preload("Gender").Preload("RelationshipType").Preload("InterestedGenders").Preload("Interests").Preload("Photos").Preload("Photos.Media").
					First(&u, "entity_id = ?", ent.ID).Error; err == nil {
					item.User = &u
				}
			case entities.EntityTypeGroup:
				var g entities.Group
				if err := s.db.
					Preload("Members").
					Preload("Members.User").
					Preload("Members.User.Gender").
					Preload("Members.User.RelationshipType").
					Preload("Members.User.InterestedGenders").
					Preload("Members.User.Interests").
					Preload("Members.User.Languages").
					Preload("Members.User.Photos", func(db *gorm.DB) *gorm.DB { return db.Order("is_main DESC, created_at ASC") }).
					Preload("Members.User.Photos.Media").
					First(&g, "entity_id = ?", ent.ID).Error; err == nil {
					item.Group = &g
				}
			}
			results = append(results, item)
		}
	}

	return results, nil
}

// requireEntityOwner verifies that userID may act as entityID: it is their own
// profile entity or the entity of a group they belong to. Entity IDs come from
// the client, so every action taken "as" an entity must pass through here.
func (s *swipeService) requireEntityOwner(ctx context.Context, userID, entityID uuid.UUID) error {
	for _, owned := range s.getUserEntityIDs(ctx, userID) {
		if owned == entityID {
			return nil
		}
	}
	return ErrNotEntityOwner
}

// DeleteMatch unmatches swiperEntityID from targetEntityID on behalf of userID.
// It removes the match and both swipes, and ends their chat: it disappears for
// both sides at once, but its messages are kept for EndedChatRetention as
// evidence should one of them report the other.
func (s *swipeService) DeleteMatch(ctx context.Context, userID, swiperEntityID, targetEntityID uuid.UUID) error {
	if err := s.requireEntityOwner(ctx, userID, swiperEntityID); err != nil {
		return err
	}

	// Only an existing match can be unmatched. Without this check the call
	// would still delete the other side's like and record an unmatch penalty
	// against any entity the caller names.
	id1, id2 := swiperEntityID, targetEntityID
	if id1.String() > id2.String() {
		id1, id2 = id2, id1
	}
	var matches int64
	if err := s.db.WithContext(ctx).Model(&entities.Match{}).
		Where("entity1_id = ? AND entity2_id = ?", id1, id2).
		Count(&matches).Error; err != nil {
		return err
	}
	if matches == 0 {
		return ErrMatchNotFound
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 1. Delete actual match from repository
		if err := s.swipeRepo.DeleteMatch(ctx, swiperEntityID, targetEntityID); err != nil {
			return err
		}

		// 2. Record Unmatch for penalty scoring (Lost features restoration)
		unmatch := entities.EntityUnmatch{
			SwiperEntityID: swiperEntityID,
			TargetEntityID: targetEntityID,
		}
		return tx.Create(&unmatch).Error
	})
}

func (s *swipeService) GetLikesSummary(ctx context.Context, userID uuid.UUID) (*LikesSummary, error) {
	expiryHours := s.config.GetInt("like_expiry_hours", 72)
	entityIDs := s.getUserEntityIDs(ctx, userID)
	delay := s.likeDelayMinutes(ctx, userID)

	count, err := s.swipeRepo.CountLikesYou(ctx, entityIDs, expiryHours, delay)
	if err != nil {
		return nil, err
	}

	// Get the last liker photo
	lastLikes, err := s.swipeRepo.GetLikesYou(ctx, entityIDs, 1, 0, expiryHours, delay)
	var lastPhoto *entities.Media
	if err == nil && len(lastLikes) > 0 {
		var lastLikerEnt entities.Entity
		if err := s.db.First(&lastLikerEnt, "id = ?", lastLikes[0].SwiperEntityID).Error; err == nil {
			if lastLikerEnt.Type == entities.EntityTypeUser {
				var u entities.User
				if err := s.db.Preload("Photos").Preload("Photos.Media").First(&u, "entity_id = ?", lastLikerEnt.ID).Error; err == nil {
					if mainPhoto := u.GetMainPhotoProfile(); mainPhoto != nil {
						lastPhoto = mainPhoto.Media
					}
				}
			}
		}
	}

	return &LikesSummary{
		Count:     int(count),
		LastPhoto: lastPhoto,
	}, nil
}

// Unlike withdraws the like swiperEntityID gave targetEntityID, on behalf of userID.
func (s *swipeService) RewindSwipe(ctx context.Context, userID, swiperEntityID, swipedEntityID uuid.UUID) error {
	if err := s.requireEntityOwner(ctx, userID, swiperEntityID); err != nil {
		return err
	}
	allowed, _, err := s.subscription.HasFeature(ctx, userID, FeatureRewind)
	if err != nil {
		return err
	}
	if !allowed {
		return ErrRewindNotInPlan
	}

	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// The user row serializes this with the user's swipes (CreateSwipe
		// locks it too), so the most recent swipe cannot change under us.
		var user entities.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", userID).Error; err != nil {
			return err
		}

		// Only the most recent swipe can be rewound...
		var last entities.Swipe
		err := tx.Where("swiper_entity_id = ?", swiperEntityID).Order("updated_at DESC").First(&last).Error
		if errors.Is(err, gorm.ErrRecordNotFound) || (err == nil && last.SwipedEntityID != swipedEntityID) {
			return ErrNothingToRewind
		}
		if err != nil {
			return err
		}
		// ...and only a pass: a like or a crush has been sent and stays.
		if last.Direction != entities.SwipeDirectionPass {
			return ErrRewindOnlyPass
		}

		if err := tx.Delete(&last).Error; err != nil {
			return err
		}

		// The pass had cleared their like: it comes back as it was.
		if last.ClearedLikeDirection != nil {
			restored := entities.Swipe{
				SwiperEntityID: swipedEntityID,
				SwipedEntityID: swiperEntityID,
				Direction:      *last.ClearedLikeDirection,
			}
			if last.ClearedLikeAt != nil {
				restored.CreatedAt = *last.ClearedLikeAt
				restored.UpdatedAt = *last.ClearedLikeAt
			}
			// They may have swiped again since: theirs wins.
			if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&restored).Error; err != nil {
				return err
			}
		}

		// A free user's daily count gets the swipe back.
		today := time.Now().UTC().Format(time.DateOnly)
		if !user.IsPremium && user.SwipeCountToday > 0 && user.SwipeCountDate != nil && user.SwipeCountDate.Format(time.DateOnly) == today {
			return tx.Model(&user).Update("swipe_count_today", user.SwipeCountToday-1).Error
		}
		return nil
	})
}

func (s *swipeService) Unlike(ctx context.Context, userID, swiperEntityID, targetEntityID uuid.UUID) error {
	if err := s.requireEntityOwner(ctx, userID, swiperEntityID); err != nil {
		return err
	}
	return s.swipeRepo.DeleteSwipe(ctx, swiperEntityID, targetEntityID)
}
