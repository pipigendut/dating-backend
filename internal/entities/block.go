package entities

import (
	"time"

	"github.com/google/uuid"
)

// UserBlock is a user blocking an entity: another user or a group. The effect
// is mutual; see the blocked_entity_ids SQL function (migration 000010) for the
// exact rule.
type UserBlock struct {
	ID              uuid.UUID `gorm:"type:uuid;primaryKey"`
	CreatedAt       time.Time
	BlockerUserID   uuid.UUID `gorm:"type:uuid;not null"`
	BlockedEntityID uuid.UUID `gorm:"type:uuid;not null"`

	BlockedEntity *Entity `gorm:"foreignKey:BlockedEntityID"`
}

func (UserBlock) TableName() string { return "user_blocks" }
