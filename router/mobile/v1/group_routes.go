package v1

import (
	"time"

	"github.com/gin-gonic/gin"
)

func registerGroupRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	limit := cfg.RateLimiter

	// Public group invite validation. Limited per address against guessing
	// invite codes.
	v1.GET("/group-invites/validate", limit.PerIP("group-invite-validate", 30, time.Minute), h.Group.ValidateInvite)

	groups := v1.Group("/groups")
	groups.Use(cfg.AuthMiddleware)
	{
		groups.POST("", limit.PerUser("group-create", 10, time.Hour), h.Group.CreateGroup)
		groups.GET("/me", h.Group.GetMyGroup)
		groups.DELETE("/:id", h.Group.DisbandGroup)
		groups.POST("/:id/leave", h.Group.LeaveGroup)
		groups.DELETE("/:id/members/:user_id", h.Group.KickMember)
		invite := limit.PerUser("group-invite", 30, time.Hour)
		groups.POST("/:id/invite", invite, h.Group.InviteToGroup)
		groups.POST("/:id/invite-link", invite, h.Group.GenerateInviteLink)
	}

	// Protected accept invite
	v1.POST("/group-invites/accept", cfg.AuthMiddleware, limit.PerUser("group-invite-accept", 20, time.Minute), h.Group.AcceptInvite)
}
