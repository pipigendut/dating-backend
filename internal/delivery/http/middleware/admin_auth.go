package middleware

import (
	"errors"
	"net/http"
	"strings"

	"github.com/pipigendut/dating-backend/internal/logging"

	"github.com/gin-gonic/gin"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	"github.com/pipigendut/dating-backend/internal/rbac"
	adminsvc "github.com/pipigendut/dating-backend/internal/services/admin"
)

const adminPrincipalKey = "adminPrincipal"

// AdminAuth authenticates admin API requests with an admin access token. App
// user tokens are rejected: they are signed with a different secret.
func AdminAuth(authSvc *adminsvc.AuthService) gin.HandlerFunc {
	return func(c *gin.Context) {
		header := c.GetHeader("Authorization")
		token, ok := strings.CutPrefix(header, "Bearer ")
		if !ok || token == "" {
			base.Error(c, http.StatusUnauthorized, "Authentication required", nil)
			c.Abort()
			return
		}

		principal, err := authSvc.Authenticate(c.Request.Context(), token)
		if err != nil {
			message := "Invalid or expired token"
			if errors.Is(err, adminsvc.ErrAccountInactive) {
				message = err.Error()
			}
			base.Error(c, http.StatusUnauthorized, message, nil)
			c.Abort()
			return
		}

		c.Set(adminPrincipalKey, principal)
		if principal.Admin != nil {
			c.Request = c.Request.WithContext(logging.WithAdminID(c.Request.Context(), principal.Admin.ID.String()))
		}
		c.Next()
	}
}

// RequirePermission lets the request through only when the admin holds perm.
// It must run after AdminAuth.
// RequireAnyPermission lets through admins holding at least one of perms.
func RequireAnyPermission(perms ...rbac.Permission) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal := AdminPrincipal(c)
		if principal == nil {
			base.Error(c, http.StatusUnauthorized, "Authentication required", nil)
			c.Abort()
			return
		}
		for _, p := range perms {
			if principal.Can(p) {
				c.Next()
				return
			}
		}
		base.Error(c, http.StatusForbidden, "You do not have permission to do this", gin.H{"required_permission": perms})
		c.Abort()
	}
}

func RequirePermission(perm rbac.Permission) gin.HandlerFunc {
	return func(c *gin.Context) {
		principal := AdminPrincipal(c)
		if principal == nil {
			base.Error(c, http.StatusUnauthorized, "Authentication required", nil)
			c.Abort()
			return
		}
		if !principal.Can(perm) {
			base.Error(c, http.StatusForbidden, "You do not have permission to do this", gin.H{"required_permission": perm})
			c.Abort()
			return
		}
		c.Next()
	}
}

// AdminPrincipal returns the authenticated admin of the request, or nil.
func AdminPrincipal(c *gin.Context) *adminsvc.Principal {
	v, ok := c.Get(adminPrincipalKey)
	if !ok {
		return nil
	}
	p, _ := v.(*adminsvc.Principal)
	return p
}
