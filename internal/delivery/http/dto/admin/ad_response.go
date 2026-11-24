package admindto

import (
	"time"

	"github.com/google/uuid"
)

type AdResponse struct {
	ID        uuid.UUID      `json:"id"`
	Source    string         `json:"source"`
	Placement string         `json:"placement"`
	ImageURL  string         `json:"image_url"`
	Media     *MediaResponse `json:"media,omitempty"`
	Link      string         `json:"link"`
	Sponsor   string         `json:"sponsor"`
	IsActive  bool           `json:"is_active"`
	SortOrder int            `json:"sort_order"`
	CreatedAt time.Time      `json:"created_at"`
}
