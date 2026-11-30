package dtov1

import (
	"github.com/google/uuid"
)

type MatchResponse struct {
	IsMatch       bool            `json:"is_match"`
	MatchID       uuid.UUID       `json:"match_id,omitempty"`
	MatchedEntity *EntityResponse `json:"matched_entity,omitempty"`
}

// IncomingLikeResponse is a like you received. Without the see_likes plan
// feature it is locked: no entity (who sent it), and blurred_photos stand in.
type IncomingLikeResponse struct {
	// ID is the like's own (not who sent it): a stable key across pages.
	ID     string          `json:"id"`
	Entity *EntityResponse `json:"entity,omitempty"`
	Locked bool            `json:"locked"`
	// BlurredPhotos are tiny JPEG data URLs, one per person (a user, or up to
	// four group members), for the app to scale up blurred. Locked likes only.
	BlurredPhotos  []string `json:"blurred_photos,omitempty"`
	IsCrush        bool     `json:"is_crush"`
	IsBoosted      bool     `json:"is_boosted"`
	SwipeTime      string   `json:"swipe_time"`
	TargetEntityID string   `json:"target_entity_id"`
}

type SentLikeResponse struct {
	ID             string         `json:"id"`
	Entity         EntityResponse `json:"entity"`
	IsCrush        bool           `json:"is_crush"`
	IsBoosted      bool           `json:"is_boosted"`
	CreatedAt      string         `json:"created_at"`
	ExpiresAt      string         `json:"expires_at"`
	SwiperEntityID string         `json:"swiper_entity_id"`
}

type LikesSummaryResponse struct {
	Count int `json:"count"`
	// LastPhoto is the most recent liker's main photo, blurred (a tiny JPEG
	// data URL), or "": it never shows who it is.
	LastPhoto string `json:"last_photo"`
}
