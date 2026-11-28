package dtov1

import (
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// SwipeRequest records a swipe: LIKE, PASS or CRUSH.
type SwipeRequest struct {
	SwiperEntityID uuid.UUID               `json:"swiper_entity_id" binding:"required"`
	SwipedEntityID uuid.UUID               `json:"swiped_entity_id" binding:"required"`
	Direction      entities.SwipeDirection `json:"direction" binding:"required,oneof=LIKE PASS CRUSH" swaggertype:"string"`
}

// RewindSwipeRequest names the pass to take back: the swiper's most recent swipe.
type RewindSwipeRequest struct {
	SwiperEntityID uuid.UUID `json:"swiper_entity_id" binding:"required"`
	SwipedEntityID uuid.UUID `json:"swiped_entity_id" binding:"required"`
}

type UnlikeRequest struct {
	TargetEntityID uuid.UUID `json:"target_entity_id" binding:"required"`
}

type SwipeCandidatesFilter struct {
	Distance *int `json:"distance" form:"distance"`
	// StrictDistance true: only candidates within distance. False: those first,
	// then the nearest ones beyond it once they run out.
	StrictDistance    bool     `json:"strict_distance" form:"strict_distance"`
	MinAge            *int     `json:"min_age" form:"min_age"`
	MaxAge            *int     `json:"max_age" form:"max_age"`
	Genders           []string `json:"genders" form:"genders"`
	Interests         []string `json:"interests" form:"interests"`
	RelationshipTypes []string `json:"relationship_types" form:"relationship_types"`
	// Latitude and Longitude move the search center. They are only used when
	// the user's plan has passport_mode; otherwise the user's own location is.
	Latitude       *float64 `json:"latitude" form:"latitude"`
	Longitude      *float64 `json:"longitude" form:"longitude"`
	MinHeight      *int     `json:"min_height" form:"min_height"`
	MaxHeight      *int     `json:"max_height" form:"max_height"`
	SwiperEntityID string   `form:"swiper_entity_id" binding:"required"`
	EntityType     string   `json:"entity_type" form:"entity_type"` // "user" or "group", empty = all
}
