package services

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/repository"
	"golang.org/x/sync/errgroup"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var swipeLogger = logging.Component("swipe")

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

// FeatureSeeLikes is the plan feature that shows who liked you. Without it
// the likes come without who sent them: a blurred photo stands in.
const FeatureSeeLikes = "see_likes"

// BlurredPreviews makes a photo's blurred stand-in (MediaService).
type BlurredPreviews interface {
	BlurredPreview(ctx context.Context, media *entities.Media) (string, error)
}

// previewWorkers is how many blurred previews are made at once for a page.
const previewWorkers = 4

// FeaturePassportMode is the plan feature that lets a user search around a
// location other than their own (Explorer Mode in the app).
const FeaturePassportMode = "passport_mode"

// defaultDistanceKm is the search radius when the filter has none.
const defaultDistanceKm = 50

type SwipeFilter struct {
	SwiperEntityID uuid.UUID
	Distance       *int
	// StrictDistance keeps every candidate within Distance. Otherwise
	// candidates within Distance come first and, once those run out, the
	// nearest ones beyond it follow.
	StrictDistance    bool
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
	// LastPhotoPreview is the blurred main photo of the most recent liker, or
	// "": the summary never shows who it is, plan or not.
	LastPhotoPreview string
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
	previews     BlurredPreviews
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
	previews BlurredPreviews,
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
		previews:     previews,
	}
}

// withRanking fills the ranking configs into a candidate query: whether a
// user is premium, the bonus of premium and boosted profiles and of those who sent the swiper a crush, and
// how much the score weighs against chance. They are numbers read from the
// configs and the swiper's id, never user input.
func (s *swipeService) withRanking(query string, swiperEntityID uuid.UUID) string {
	num := func(key string) string {
		return strconv.FormatFloat(s.config.Float(key), 'f', -1, 64)
	}
	return strings.NewReplacer(
		"{{premium_score}}", num("premium_score"),
		"{{boost_score}}", num("boost_score"),
		"{{score_weight}}", num("score_weight"),
		"{{random_weight}}", num("random_weight"),
		"{{crush_score_bonus}}", num("crush_score_bonus"),
		"{{swiper_entity}}", swiperEntityID.String(),
		"{{premium_u}}", repository.RunningSubscription("u.id"),
		"{{premium_uo}}", repository.RunningSubscription("uo.id"),
	).Replace(query)
}

// searchCenter returns the point candidates are searched around: the location
// in the filter when the user's plan has passport_mode, otherwise owner's own
// location (the swiper, or a group's creator). A location sent without the
// feature is ignored rather than rejected, since the app always sends one.
func (s *swipeService) searchCenter(ctx context.Context, userID uuid.UUID, filter SwipeFilter, owner *entities.User) (float64, float64, error) {
	lat, lng := 0.0, 0.0
	if owner.Latitude != nil {
		lat = *owner.Latitude
	}
	if owner.Longitude != nil {
		lng = *owner.Longitude
	}
	if filter.Latitude == nil || filter.Longitude == nil {
		return lat, lng, nil
	}
	passport, _, err := s.subscription.HasFeature(ctx, userID, FeaturePassportMode)
	if err != nil {
		return 0, 0, err
	}
	if !passport {
		return lat, lng, nil
	}
	return *filter.Latitude, *filter.Longitude, nil
}

// distanceSQL is the great-circle distance in km from (lat, lng) to the point
// in latCol/lngCol. The center is written as numeric literals, so it can be
// used in the SELECT list, WHERE and ORDER BY without placeholders.
func distanceSQL(latCol, lngCol string, lat, lng float64) string {
	la := strconv.FormatFloat(lat, 'f', -1, 64)
	ln := strconv.FormatFloat(lng, 'f', -1, 64)
	return fmt.Sprintf("(6371 * acos(least(1.0, cos(radians(%[1]s)) * cos(radians(%[3]s)) * cos(radians(%[4]s) - radians(%[2]s)) + sin(radians(%[1]s)) * sin(radians(%[3]s)))))",
		la, ln, latCol, lngCol)
}

// candidateOrder ranks candidate_entities (which has raw_score and dist).
// Strict: by score, as candidates are already within the distance. Otherwise
// candidates within distanceKm first, by score; then the rest, nearest first;
// candidates without a location last.
func candidateOrder(strict bool, distanceKm int) string {
	byScore := "(raw_score * {{score_weight}}) + (RANDOM() * 100 * {{random_weight}})"
	if strict {
		return "ORDER BY " + byScore + " DESC"
	}
	return fmt.Sprintf("ORDER BY (dist <= %[1]d) DESC NULLS LAST, CASE WHEN dist <= %[1]d THEN %[2]s END DESC NULLS LAST, dist ASC NULLS LAST",
		distanceKm, byScore)
}

// GetSwipeUserCandidates returns only User-type candidates for a user swiper.
// Clean implementation without any group-swiper logic.
func (s *swipeService) GetSwipeUserCandidates(ctx context.Context, userID uuid.UUID, filter SwipeFilter, limit int) ([]SwipeCandidate, error) {
	now := time.Now()
	if filter.SwiperEntityID == uuid.Nil {
		return nil, errors.New("swiper_entity_id is required")
	}
	if err := s.requireInSwipe(ctx, userID); err != nil {
		return nil, err
	}

	// 1. Configs
	cooldownBoost := s.config.Float("swipe_impression_cooldown_boost")
	cooldownPremium := s.config.Float("swipe_impression_cooldown_premium")
	cooldownFree := s.config.Float("swipe_impression_cooldown_free")
	recycleMinutes := s.config.Float("pass_recycle_minutes")

	// 2. Get swiper user
	var swiperUser entities.User
	if err := s.db.WithContext(ctx).Preload("InterestedGenders").First(&swiperUser, "entity_id = ?", filter.SwiperEntityID).Error; err != nil {
		return nil, err
	}

	// 3. Where to search from, and how far
	lat, lng, err := s.searchCenter(ctx, userID, filter, &swiperUser)
	if err != nil {
		return nil, err
	}
	dist := distanceSQL("u.latitude", "u.longitude", lat, lng)
	distLimit := defaultDistanceKm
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
					CASE WHEN {{premium_u}} THEN {{premium_score}} ELSE 0 END +
					CASE WHEN EXISTS (SELECT 1 FROM entity_boosts eb WHERE eb.entity_id = e.id AND eb.expires_at > NOW()) THEN {{boost_score}} ELSE 0 END -
					CASE WHEN ru.id IS NOT NULL THEN 1000 ELSE 0 END +
					-- They sent the swiper a crush: show them early.
					CASE WHEN EXISTS (SELECT 1 FROM swipes cs WHERE cs.swiper_entity_id = e.id
						AND cs.swiped_entity_id = '{{swiper_entity}}' AND cs.direction = 'CRUSH') THEN {{crush_score_bonus}} ELSE 0 END
				) as raw_score,
				ri.last_shown,
				{{dist}} AS dist
			FROM entities e
			JOIN users u ON (e.type = 'user' AND u.entity_id = e.id AND u.deleted_at IS NULL AND u.status = 'active' AND NOT u.hidden_from_swipe)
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
		filter.SwiperEntityID,             // recent_impressions
		filter.SwiperEntityID,             // recent_unmatches
		filter.SwiperEntityID,             // e.id != swiper
		swiperUser.ID,                     // u.id != swiper user
		filter.SwiperEntityID,             // NOT EXISTS swipe
		s.config.Int("like_expiry_hours"), // like expiry
		recycleMinutes,                    // recycle duration
		filter.SwiperEntityID,             // NOT EXISTS matches side 1
		filter.SwiperEntityID,             // NOT EXISTS matches side 2
		filter.SwiperEntityID,             // blocked_entity_ids
	}

	// Distance: a hard limit only when strict; otherwise it orders the results.
	if filter.StrictDistance {
		query += " AND {{dist}} <= ? "
		args = append(args, distLimit)
	}

	// Profile filters
	if filter.MinAge != nil {
		query += " AND u.date_of_birth <= ? "
		args = append(args, entities.BornBy(*filter.MinAge, now))
	}
	if filter.MaxAge != nil {
		query += " AND u.date_of_birth > ? "
		args = append(args, entities.BornBy(*filter.MaxAge+1, now))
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
					WHEN {{premium_u}} THEN CAST(? AS FLOAT) * INTERVAL '1 minute'
					ELSE CAST(? AS FLOAT) * INTERVAL '1 minute'
				END
			)
		)
	`
	args = append(args, cooldownBoost, cooldownPremium, cooldownFree)

	query += `
		)
		SELECT id FROM candidate_entities
		` + candidateOrder(filter.StrictDistance, distLimit) + `
		LIMIT ?
	`
	args = append(args, limit)
	query = strings.ReplaceAll(query, "{{dist}}", dist)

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
			Preload("Subscriptions", repository.RunningSubscriptionPreload).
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
	now := time.Now()
	if filter.SwiperEntityID == uuid.Nil {
		return nil, errors.New("swiper_entity_id is required")
	}
	if err := s.requireInSwipe(ctx, userID); err != nil {
		return nil, err
	}

	// 1. Configs
	cooldownBoost := s.config.Float("swipe_impression_cooldown_boost")
	cooldownPremium := s.config.Float("swipe_impression_cooldown_premium")
	cooldownFree := s.config.Float("swipe_impression_cooldown_free")
	recycleMinutes := s.config.Float("pass_recycle_minutes")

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

	// 3. Where to search from (the group creator's location, or the filter's
	// with passport_mode on the requesting user's plan), and how far
	lat, lng, err := s.searchCenter(ctx, userID, filter, &swiperUser)
	if err != nil {
		return nil, err
	}
	dist := distanceSQL("COALESCE(u.latitude, uo.latitude)", "COALESCE(u.longitude, uo.longitude)", lat, lng)
	distLimit := defaultDistanceKm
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
					CASE WHEN ({{premium_u}} OR {{premium_uo}}) THEN {{premium_score}} ELSE 0 END +
					CASE WHEN EXISTS (SELECT 1 FROM entity_boosts eb WHERE eb.entity_id = e.id AND eb.expires_at > NOW()) THEN {{boost_score}} ELSE 0 END -
					CASE WHEN ru.id IS NOT NULL THEN 1000 ELSE 0 END +
					-- They sent the swiper a crush: show them early.
					CASE WHEN EXISTS (SELECT 1 FROM swipes cs WHERE cs.swiper_entity_id = e.id
						AND cs.swiped_entity_id = '{{swiper_entity}}' AND cs.direction = 'CRUSH') THEN {{crush_score_bonus}} ELSE 0 END
				) as raw_score,
				ri.last_shown,
				{{dist}} AS dist
			FROM entities e
			LEFT JOIN users u ON (e.type = 'user' AND u.entity_id = e.id AND u.deleted_at IS NULL)
			LEFT JOIN groups gr ON (e.type = 'group' AND gr.entity_id = e.id)
			LEFT JOIN users uo ON (e.type = 'group' AND uo.id = gr.created_by AND uo.deleted_at IS NULL)
			LEFT JOIN recent_impressions ri ON ri.shown_entity_id = e.id
			LEFT JOIN recent_unmatches ru ON ru.target_entity_id = e.id
			WHERE e.id != ?
			AND (
				(e.type = 'user' AND u.status = 'active' AND NOT u.hidden_from_swipe) OR
				(e.type = 'group' AND uo.id IS NOT NULL AND NOT uo.hidden_from_swipe)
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
		s.config.Int("like_expiry_hours"),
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

	// Distance: a hard limit only when strict; otherwise it orders the results.
	if filter.StrictDistance {
		query += " AND {{dist}} <= ? "
		args = append(args, distLimit)
	}

	// Profile filters
	if filter.MinAge != nil {
		query += " AND COALESCE(u.date_of_birth, uo.date_of_birth) <= ? "
		args = append(args, entities.BornBy(*filter.MinAge, now))
	}
	if filter.MaxAge != nil {
		query += " AND COALESCE(u.date_of_birth, uo.date_of_birth) > ? "
		args = append(args, entities.BornBy(*filter.MaxAge+1, now))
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
					WHEN {{premium_u}} THEN CAST(? AS FLOAT) * INTERVAL '1 minute'
					ELSE CAST(? AS FLOAT) * INTERVAL '1 minute'
				END
			)
		)
	`
	args = append(args, cooldownBoost, cooldownPremium, cooldownFree)

	query += `
		)
		SELECT id FROM candidate_entities
		` + candidateOrder(filter.StrictDistance, distLimit) + `
		LIMIT ?
	`
	args = append(args, limit)
	query = strings.ReplaceAll(query, "{{dist}}", dist)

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
				Preload("Subscriptions", repository.RunningSubscriptionPreload).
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

// requireInSwipe refuses a user who turned Show me in Swipe off.
func (s *swipeService) requireInSwipe(ctx context.Context, userID uuid.UUID) error {
	var hidden bool
	if err := s.db.WithContext(ctx).Model(&entities.User{}).Where("id = ?", userID).Select("hidden_from_swipe").Scan(&hidden).Error; err != nil {
		return err
	}
	if hidden {
		return ErrHiddenFromSwipe
	}
	return nil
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

	// Swipe is for people in it: the swiper, and the target (a user, or a
	// group whose creator is).
	if err := s.requireInSwipe(ctx, swiperUserID); err != nil {
		return nil, nil, err
	}
	var inSwipe bool
	if err := s.db.WithContext(ctx).Raw(`SELECT EXISTS (
		SELECT 1 FROM entities e
		LEFT JOIN users u ON e.type = 'user' AND u.entity_id = e.id
		LEFT JOIN groups g ON e.type = 'group' AND g.entity_id = e.id
		LEFT JOIN users uo ON uo.id = g.created_by
		WHERE e.id = ? AND NOT COALESCE(u.hidden_from_swipe, uo.hidden_from_swipe, true))`, swipedEntityID).Scan(&inSwipe).Error; err != nil {
		return nil, nil, err
	}
	if !inSwipe {
		return nil, nil, ErrEntityNotFound
	}

	// The two sides blocked each other: treat the target as gone.
	var blocked bool
	if err := s.db.WithContext(ctx).Raw("SELECT entities_blocked(?, ?)", swiperEntityID, swipedEntityID).Scan(&blocked).Error; err != nil {
		return nil, nil, err
	}
	if blocked {
		return nil, nil, ErrEntityNotFound
	}

	// Likes are limited per window (like_limit_window_minutes) unless the
	// plan has unlimited likes. Passes are never limited.
	likeLimit := 0
	var likeWindow time.Duration
	if direction == entities.SwipeDirectionLike {
		unlimited, _, err := s.subscription.HasFeature(ctx, swiperUserID, FeatureUnlimitedLikes)
		if err != nil {
			return nil, nil, err
		}
		if !unlimited {
			likeLimit = s.config.Int("max_limit_likes_free")
			likeWindow = time.Duration(s.config.Int("like_limit_window_minutes")) * time.Minute
		}
	}

	var match *entities.Match
	var matchedEntity *entities.Entity

	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// 2. Lock the swiper: their swipes go one at a time, so two likes at
		// once cannot both pass the limit.
		var user entities.User
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", swiperUserID).Error; err != nil {
			return err
		}
		now := time.Now()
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
		}

		// 3. The like limit, over the last likeWindow (rolling).
		if likeLimit > 0 {
			var liked int64
			if err := tx.Model(&entities.Swipe{}).
				Where("swiper_entity_id = ? AND swiped_entity_id <> ? AND direction = ? AND updated_at >= ?",
					swiperEntityID, swipedEntityID, entities.SwipeDirectionLike, now.Add(-likeWindow)).
				Count(&liked).Error; err != nil {
				return err
			}
			if liked >= int64(likeLimit) {
				return ErrLikeLimitReached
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
	// SwipeID is the like itself: a key for the list that says nothing of
	// who sent it.
	SwipeID        uuid.UUID
	Entity         entities.Entity
	User           *entities.User
	Group          *entities.Group
	IsCrush        bool
	IsBoosted      bool
	CreatedAt      time.Time
	TargetEntityID uuid.UUID
	// Locked: the viewer's plan has no see_likes. Entity, User and Group are
	// then empty, and BlurredPhotos stands in for who it is (one per person:
	// a user's main photo, or up to four group members').
	Locked        bool
	BlurredPhotos []string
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
	s.db.WithContext(ctx).Raw("SELECT "+repository.RunningSubscription("?"), userID).Scan(&premium)
	if premium {
		return s.config.Int("incoming_like_delay_premium")
	}
	return s.config.Int("incoming_like_delay_free")
}

// likeNotificationDelay is when the target hears of a like: once it shows in
// their list. A user's own plan decides; a group gets the free delay (its
// members see it at different times, so the notice waits for the latest).
func (s *swipeService) likeNotificationDelay(ctx context.Context, targetEntityID uuid.UUID) time.Duration {
	var target entities.User
	if err := s.db.WithContext(ctx).Select("id").First(&target, "entity_id = ?", targetEntityID).Error; err == nil {
		return time.Duration(s.likeDelayMinutes(ctx, target.ID)) * time.Minute
	}
	return time.Duration(s.config.Int("incoming_like_delay_free")) * time.Minute
}

func (s *swipeService) GetIncomingLikes(ctx context.Context, userID uuid.UUID, limit, offset int) ([]IncomingLike, error) {
	expiryHours := s.config.Int("like_expiry_hours")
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
				SwipeID:        sw.ID,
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
			// A deleted account (its swipes not cleaned up yet) or group.
			if item.User == nil && item.Group == nil {
				continue
			}
			results = append(results, item)
		}
	}

	seesLikers, _, err := s.subscription.HasFeature(ctx, userID, FeatureSeeLikes)
	if err != nil {
		return nil, err
	}
	if !seesLikers {
		s.lockLikes(ctx, results)
	}
	return results, nil
}

// lockLikes takes who sent each like out of likes, leaving their photos blurred.
func (s *swipeService) lockLikes(ctx context.Context, likes []IncomingLike) {
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(previewWorkers)
	for i := range likes {
		like := &likes[i]
		people := []*entities.User{like.User}
		if like.Group != nil {
			people = people[:0]
			for j := range like.Group.Members {
				if len(people) == 4 {
					break
				}
				people = append(people, like.Group.Members[j].User)
			}
		}
		like.BlurredPhotos = make([]string, len(people))
		for j, person := range people {
			g.Go(func() error {
				like.BlurredPhotos[j] = s.blurredMainPhoto(gctx, person)
				return nil
			})
		}
		like.Locked = true
		like.Entity, like.User, like.Group = entities.Entity{}, nil, nil
	}
	_ = g.Wait()
}

// blurredMainPhoto is user's main photo blurred, or "" (no photo, or it could
// not be read: the app shows its placeholder).
func (s *swipeService) blurredMainPhoto(ctx context.Context, user *entities.User) string {
	main := user.GetMainPhotoProfile()
	if main == nil {
		return ""
	}
	preview, err := s.previews.BlurredPreview(ctx, main.Media)
	if err != nil {
		swipeLogger.ErrorContext(ctx, "blurred preview failed", "error", err)
		return ""
	}
	return preview
}

type SentLike struct {
	SwipeID        uuid.UUID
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
	expiryHours := s.config.Int("like_expiry_hours")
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
				SwipeID:        sw.ID,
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
			// A deleted account (its swipes not cleaned up yet) or group.
			if item.User == nil && item.Group == nil {
				continue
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
	expiryHours := s.config.Int("like_expiry_hours")
	entityIDs := s.getUserEntityIDs(ctx, userID)
	delay := s.likeDelayMinutes(ctx, userID)

	count, err := s.swipeRepo.CountLikesYou(ctx, entityIDs, expiryHours, delay)
	if err != nil {
		return nil, err
	}

	// The most recent liker's photo, blurred.
	lastLikes, err := s.swipeRepo.GetLikesYou(ctx, entityIDs, 1, 0, expiryHours, delay)
	var lastPhoto string
	if err == nil && len(lastLikes) > 0 {
		var lastLikerEnt entities.Entity
		if err := s.db.First(&lastLikerEnt, "id = ?", lastLikes[0].SwiperEntityID).Error; err == nil {
			if lastLikerEnt.Type == entities.EntityTypeUser {
				var u entities.User
				if err := s.db.Preload("Photos").Preload("Photos.Media").First(&u, "entity_id = ?", lastLikerEnt.ID).Error; err == nil {
					lastPhoto = s.blurredMainPhoto(ctx, &u)
				}
			}
		}
	}

	return &LikesSummary{
		Count:            int(count),
		LastPhotoPreview: lastPhoto,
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

		return nil
	})
}

func (s *swipeService) Unlike(ctx context.Context, userID, swiperEntityID, targetEntityID uuid.UUID) error {
	if err := s.requireEntityOwner(ctx, userID, swiperEntityID); err != nil {
		return err
	}
	return s.swipeRepo.DeleteSwipe(ctx, swiperEntityID, targetEntityID)
}
