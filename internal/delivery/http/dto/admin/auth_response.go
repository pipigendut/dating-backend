package admindto

import (
	"time"
)

type TokenResponse struct {
	AccessToken      string    `json:"access_token"`
	AccessExpiresAt  time.Time `json:"access_expires_at"`
	RefreshToken     string    `json:"refresh_token"`
	RefreshExpiresAt time.Time `json:"refresh_expires_at"`
}

type LoginResponse struct {
	TokenResponse
	Admin MeResponse `json:"admin"`
}

// MeResponse is the signed-in admin and what they may do.
type MeResponse struct {
	AdminResponse
	Permissions []string `json:"permissions"`
	IsSuper     bool     `json:"is_super"`
}
