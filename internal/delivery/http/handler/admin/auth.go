package adminhandler

import (
	"github.com/gin-gonic/gin"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	"github.com/pipigendut/dating-backend/internal/delivery/http/middleware"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

func meta(c *gin.Context) adminsvc.ClientMeta {
	return adminsvc.ClientMeta{IP: c.ClientIP(), UserAgent: c.Request.UserAgent()}
}

func toTokens(t *adminsvc.Tokens) admindto.TokenResponse {
	return admindto.TokenResponse{
		AccessToken: t.AccessToken, AccessExpiresAt: t.AccessExpiresAt,
		RefreshToken: t.RefreshToken, RefreshExpiresAt: t.RefreshExpiresAt,
	}
}

// Login godoc
// @Summary  Sign in to the admin dashboard
// @Tags     admin-auth
// @Accept   json
// @Produce  json
// @Param    request body admindto.LoginRequest true "Credentials"
// @Success  200 {object} base.BaseResponse{data=admindto.LoginResponse}
// @Router   /auth/login [post]
func (h *Handler) Login(c *gin.Context) {
	var req admindto.LoginRequest
	if !bind(c, &req) {
		return
	}
	tokens, principal, err := h.svc.Auth.Login(c.Request.Context(), req.Email, req.Password, meta(c))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.LoginResponse{TokenResponse: toTokens(tokens), Admin: toMe(principal)})
}

// Refresh godoc
// @Summary  Exchange a refresh token for new tokens
// @Tags     admin-auth
// @Accept   json
// @Produce  json
// @Param    request body admindto.RefreshRequest true "Refresh token"
// @Success  200 {object} base.BaseResponse{data=admindto.TokenResponse}
// @Router   /auth/refresh [post]
func (h *Handler) Refresh(c *gin.Context) {
	var req admindto.RefreshRequest
	if !bind(c, &req) {
		return
	}
	tokens, err := h.svc.Auth.Refresh(c.Request.Context(), req.RefreshToken, meta(c))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, toTokens(tokens))
}

// Logout godoc
// @Summary  End the session of a refresh token
// @Tags     admin-auth
// @Accept   json
// @Param    request body admindto.RefreshRequest true "Refresh token"
// @Success  200 {object} base.BaseResponse
// @Router   /auth/logout [post]
func (h *Handler) Logout(c *gin.Context) {
	var req admindto.RefreshRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Auth.Logout(c.Request.Context(), req.RefreshToken); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}

// Me godoc
// @Summary  The signed-in admin and their permissions
// @Tags     admin-auth
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=admindto.MeResponse}
// @Router   /auth/me [get]
func (h *Handler) Me(c *gin.Context) {
	base.OK(c, toMe(middleware.AdminPrincipal(c)))
}

// ChangePassword godoc
// @Summary  Change the signed-in admin's password (signs out every session)
// @Tags     admin-auth
// @Security AdminBearer
// @Param    request body admindto.ChangePasswordRequest true "Passwords"
// @Success  200 {object} base.BaseResponse
// @Router   /auth/password [post]
func (h *Handler) ChangePassword(c *gin.Context) {
	var req admindto.ChangePasswordRequest
	if !bind(c, &req) {
		return
	}
	if err := h.svc.Accounts.ChangeOwnPassword(c.Request.Context(), actor(c), req.CurrentPassword, req.NewPassword); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}
