package admindto

import (
	"time"

	"github.com/google/uuid"
)

type RoleSummary struct {
	ID      uuid.UUID `json:"id"`
	Name    string    `json:"name"`
	IsSuper bool      `json:"is_super"`
}

type AdminResponse struct {
	ID          uuid.UUID  `json:"id"`
	Email       string     `json:"email"`
	Name        string     `json:"name"`
	IsActive    bool       `json:"is_active"`
	LastLoginAt *time.Time `json:"last_login_at,omitempty"`
	// TwoFactorEnabled: 2FA is set up (it is mandatory, so false means the
	// admin will be asked to set it up on their next sign-in).
	TwoFactorEnabled bool         `json:"two_factor_enabled"`
	CreatedAt        time.Time    `json:"created_at"`
	Role             *RoleSummary `json:"role,omitempty"`
}
