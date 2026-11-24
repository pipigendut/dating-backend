package admindto

import (
	"time"

	"github.com/google/uuid"
)

type UserSubscriptionItem struct {
	ID        uuid.UUID `json:"id"`
	UserID    uuid.UUID `json:"user_id"`
	PlanName  string    `json:"plan_name"`
	StartedAt time.Time `json:"started_at"`
	ExpiredAt time.Time `json:"expired_at"`
	IsActive  bool      `json:"is_active"`
}
