package entities

import "github.com/google/uuid"

// Advertisement represents a promotional ad in the application
type Advertisement struct {
	BaseModel
	Source    string `gorm:"type:varchar(50);not null;index" json:"source"`    // internal, sponsor, admob
	Placement string `gorm:"type:varchar(50);not null;index" json:"placement"` // carousel, card_deck, popup_modal, interstitial
	ImageURL  string `gorm:"type:text" json:"image_url"`                       // an external image; ignored when MediaID is set
	Link      string `gorm:"type:text" json:"link"`
	Sponsor   string `gorm:"type:varchar(255)" json:"sponsor"`
	IsActive  bool   `gorm:"default:true;index" json:"is_active"`
	SortOrder int    `gorm:"default:0;index" json:"sort_order"`

	// MediaID is an image uploaded from the admin dashboard.
	MediaID *uuid.UUID `gorm:"type:uuid;index" json:"media_id,omitempty"`
	Media   *Media     `gorm:"foreignKey:MediaID" json:"media,omitempty"`
}
