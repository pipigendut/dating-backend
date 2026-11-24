package admindto

import (
	"github.com/google/uuid"
)

type SaveAdRequest struct {
	Source    string     `json:"source" binding:"required"`
	Placement string     `json:"placement" binding:"required"`
	ImageURL  string     `json:"image_url"`
	MediaID   *uuid.UUID `json:"media_id"`
	Link      string     `json:"link"`
	Sponsor   string     `json:"sponsor"`
	IsActive  bool       `json:"is_active"`
	SortOrder int        `json:"sort_order"`
}
