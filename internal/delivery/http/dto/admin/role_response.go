package admindto

import (
	"time"

	"github.com/google/uuid"
)

type RoleResponse struct {
	ID          uuid.UUID `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	IsSuper     bool      `json:"is_super"`
	Permissions []string  `json:"permissions"`
	AdminCount  *int64    `json:"admin_count,omitempty"`
	CreatedAt   time.Time `json:"created_at"`
}
