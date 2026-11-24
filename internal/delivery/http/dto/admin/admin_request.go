package admindto

import (
	"github.com/google/uuid"
)

type CreateAdminRequest struct {
	Email    string    `json:"email" binding:"required"`
	Name     string    `json:"name" binding:"required"`
	Password string    `json:"password" binding:"required"`
	RoleID   uuid.UUID `json:"role_id" binding:"required"`
}

type UpdateAdminRequest struct {
	Name     *string    `json:"name"`
	RoleID   *uuid.UUID `json:"role_id"`
	IsActive *bool      `json:"is_active"`
}

type ResetPasswordRequest struct {
	Password string `json:"password" binding:"required"`
}
