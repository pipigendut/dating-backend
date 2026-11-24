package adminhandler

import (
	"encoding/base64"
	"net/http"
	"strings"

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
// @Summary      Sign in, step 1: the password
// @Description  Two-factor authentication is mandatory, so a correct password returns an MFA token for step 2: /auth/2fa/verify, or /auth/2fa/setup and /auth/2fa/activate when setup_required.
// @Tags         admin-auth
// @Accept       json
// @Produce      json
// @Param        request body admindto.LoginRequest true "Credentials"
// @Success      200 {object} base.BaseResponse{data=admindto.MFAChallengeResponse}
// @Router       /auth/login [post]
func (h *Handler) Login(c *gin.Context) {
	var req admindto.LoginRequest
	if !bind(c, &req) {
		return
	}
	challenge, err := h.svc.Auth.Login(c.Request.Context(), req.Email, req.Password, meta(c))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.MFAChallengeResponse{MFAToken: challenge.Token, ExpiresAt: challenge.ExpiresAt, SetupRequired: challenge.SetupRequired})
}

// SetupTwoFactor godoc
// @Summary  Sign in, step 2 (first time): get a 2FA secret to scan
// @Tags     admin-auth
// @Accept   json
// @Produce  json
// @Param    request body admindto.TwoFactorSetupRequest true "MFA token from /auth/login"
// @Success  200 {object} base.BaseResponse{data=admindto.TwoFactorSetupResponse}
// @Router   /auth/2fa/setup [post]
func (h *Handler) SetupTwoFactor(c *gin.Context) {
	var req admindto.TwoFactorSetupRequest
	if !bind(c, &req) {
		return
	}
	e, err := h.svc.Auth.SetupTwoFactor(c.Request.Context(), req.MFAToken)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.TwoFactorSetupResponse{
		Secret: e.Secret, OtpauthURL: e.URL, QRCode: "data:image/png;base64," + base64.StdEncoding.EncodeToString(e.QRPNG),
	})
}

// ActivateTwoFactor godoc
// @Summary  Sign in, step 3 (first time): confirm 2FA with a code
// @Description  Turns 2FA on, signs in, and returns the recovery codes (shown once).
// @Tags     admin-auth
// @Accept   json
// @Produce  json
// @Param    request body admindto.TwoFactorActivateRequest true "MFA token and code"
// @Success  200 {object} base.BaseResponse{data=admindto.TwoFactorActivateResponse}
// @Router   /auth/2fa/activate [post]
func (h *Handler) ActivateTwoFactor(c *gin.Context) {
	var req admindto.TwoFactorActivateRequest
	if !bind(c, &req) {
		return
	}
	tokens, principal, codes, err := h.svc.Auth.ActivateTwoFactor(c.Request.Context(), req.MFAToken, req.Code, meta(c))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.TwoFactorActivateResponse{
		LoginResponse: admindto.LoginResponse{TokenResponse: toTokens(tokens), Admin: toMe(principal)},
		RecoveryCodes: codes,
	})
}

// VerifyTwoFactor godoc
// @Summary  Sign in, step 2: a code from the authenticator, or a recovery code
// @Tags     admin-auth
// @Accept   json
// @Produce  json
// @Param    request body admindto.TwoFactorVerifyRequest true "MFA token and code"
// @Success  200 {object} base.BaseResponse{data=admindto.LoginResponse}
// @Router   /auth/2fa/verify [post]
func (h *Handler) VerifyTwoFactor(c *gin.Context) {
	var req admindto.TwoFactorVerifyRequest
	if !bind(c, &req) {
		return
	}
	if strings.TrimSpace(req.Code) == "" && strings.TrimSpace(req.RecoveryCode) == "" {
		base.Error(c, http.StatusBadRequest, "Enter a code or a recovery code", nil)
		return
	}
	tokens, principal, err := h.svc.Auth.VerifyTwoFactor(c.Request.Context(), req.MFAToken, req.Code, req.RecoveryCode, meta(c))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.LoginResponse{TokenResponse: toTokens(tokens), Admin: toMe(principal)})
}

// TwoFactorStatus godoc
// @Summary  The signed-in admin's 2FA status
// @Tags     admin-auth
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=admindto.TwoFactorStatusResponse}
// @Router   /auth/2fa [get]
func (h *Handler) TwoFactorStatus(c *gin.Context) {
	st, err := h.svc.Auth.TwoFactorStatus(c.Request.Context(), self(c))
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.TwoFactorStatusResponse{EnabledAt: st.EnabledAt, RecoveryCodesLeft: st.RecoveryCodesLeft})
}

// RegenerateRecoveryCodes godoc
// @Summary  Replace your recovery codes (needs a current 2FA code)
// @Tags     admin-auth
// @Security AdminBearer
// @Param    request body admindto.RecoveryCodesRequest true "Current code"
// @Success  200 {object} base.BaseResponse{data=admindto.RecoveryCodesResponse}
// @Router   /auth/2fa/recovery-codes [post]
func (h *Handler) RegenerateRecoveryCodes(c *gin.Context) {
	var req admindto.RecoveryCodesRequest
	if !bind(c, &req) {
		return
	}
	codes, err := h.svc.Auth.RegenerateRecoveryCodes(c.Request.Context(), actor(c), req.Code)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.RecoveryCodesResponse{RecoveryCodes: codes})
}

// ResetAdminTwoFactor godoc
// @Summary  Reset an admin's 2FA (super admins only)
// @Description  For an admin who lost their authenticator and recovery codes. They are signed out everywhere and set 2FA up again on their next sign-in.
// @Tags     admin-accounts
// @Security AdminBearer
// @Param    id path string true "Admin ID"
// @Success  200 {object} base.BaseResponse
// @Router   /admins/{id}/2fa/reset [post]
func (h *Handler) ResetAdminTwoFactor(c *gin.Context) {
	id, ok := pathID(c, "id")
	if !ok {
		return
	}
	if err := h.svc.Accounts.ResetTwoFactor(c.Request.Context(), actor(c), id); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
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
