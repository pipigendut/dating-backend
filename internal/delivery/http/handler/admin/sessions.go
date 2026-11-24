package adminhandler

import (
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	admindto "github.com/pipigendut/dating-backend/internal/delivery/http/dto/admin"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

func toSession(s *adminsvc.Session) admindto.SessionResponse {
	return admindto.SessionResponse{
		ID: s.ID, SignedInAt: s.SignedInAt, LastActiveAt: s.LastActiveAt, ExpiresAt: s.ExpiresAt,
		IP: s.IP, UserAgent: s.UserAgent, Current: s.Current,
	}
}

func (h *Handler) listSessions(c *gin.Context, adminID uuid.UUID) {
	sessions, err := h.svc.Accounts.ListSessions(c.Request.Context(), actor(c), adminID)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, mapEach(sessions, toSession))
}

func (h *Handler) revokeSession(c *gin.Context, adminID uuid.UUID) {
	sessionID, ok := pathID(c, "sid")
	if !ok {
		return
	}
	if err := h.svc.Accounts.RevokeSession(c.Request.Context(), actor(c), adminID, sessionID); err != nil {
		fail(c, err)
		return
	}
	base.OK(c, nil)
}

func (h *Handler) revokeOtherSessions(c *gin.Context, adminID uuid.UUID) {
	n, err := h.svc.Accounts.RevokeOtherSessions(c.Request.Context(), actor(c), adminID)
	if err != nil {
		fail(c, err)
		return
	}
	base.OK(c, admindto.RevokeSessionsResponse{Revoked: n})
}

func self(c *gin.Context) uuid.UUID { return actor(c).Principal.Admin.ID }

// ListMySessions godoc
// @Summary  The signed-in admin's open sessions
// @Tags     admin-auth
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=[]admindto.SessionResponse}
// @Router   /auth/sessions [get]
func (h *Handler) ListMySessions(c *gin.Context) { h.listSessions(c, self(c)) }

// RevokeMySession godoc
// @Summary  Sign one of your sessions out
// @Tags     admin-auth
// @Security AdminBearer
// @Param    sid path string true "Session ID"
// @Success  200 {object} base.BaseResponse
// @Router   /auth/sessions/{sid} [delete]
func (h *Handler) RevokeMySession(c *gin.Context) { h.revokeSession(c, self(c)) }

// RevokeMyOtherSessions godoc
// @Summary  Sign out every session except this one
// @Tags     admin-auth
// @Security AdminBearer
// @Success  200 {object} base.BaseResponse{data=admindto.RevokeSessionsResponse}
// @Router   /auth/sessions/revoke-others [post]
func (h *Handler) RevokeMyOtherSessions(c *gin.Context) { h.revokeOtherSessions(c, self(c)) }

// ListAdminSessions godoc
// @Summary  An admin's open sessions
// @Tags     admin-accounts
// @Security AdminBearer
// @Param    id path string true "Admin ID"
// @Success  200 {object} base.BaseResponse{data=[]admindto.SessionResponse}
// @Router   /admins/{id}/sessions [get]
func (h *Handler) ListAdminSessions(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		h.listSessions(c, id)
	}
}

// RevokeAdminSession godoc
// @Summary  Sign out one session of an admin
// @Tags     admin-accounts
// @Security AdminBearer
// @Param    id  path string true "Admin ID"
// @Param    sid path string true "Session ID"
// @Success  200 {object} base.BaseResponse
// @Router   /admins/{id}/sessions/{sid} [delete]
func (h *Handler) RevokeAdminSession(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		h.revokeSession(c, id)
	}
}

// RevokeAllAdminSessions godoc
// @Summary  Sign an admin out everywhere
// @Tags     admin-accounts
// @Security AdminBearer
// @Param    id path string true "Admin ID"
// @Success  200 {object} base.BaseResponse{data=admindto.RevokeSessionsResponse}
// @Router   /admins/{id}/sessions/revoke-all [post]
func (h *Handler) RevokeAllAdminSessions(c *gin.Context) {
	if id, ok := pathID(c, "id"); ok {
		h.revokeOtherSessions(c, id)
	}
}
