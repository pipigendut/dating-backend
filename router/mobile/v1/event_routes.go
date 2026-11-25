package v1

import (
	"time"

	"github.com/gin-gonic/gin"
)

func registerEventRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	events := v1.Group("/events")
	events.Use(cfg.AuthMiddleware)
	{
		events.GET("", h.Event.MyEvents)
		events.GET("/:id", h.Event.GetEvent)
		events.GET("/:id/participants", h.Event.ListParticipants)

		// Organizers.
		events.POST("/:id/invites", cfg.RateLimiter.PerUser("event-invite", 60, time.Hour), h.Event.InviteByEmail)
		events.POST("/:id/invite-links", cfg.RateLimiter.PerUser("event-invite-link", 60, time.Hour), h.Event.CreateInviteLink)
		events.GET("/:id/invites", h.Event.ListInvites)
		events.DELETE("/:id/invites/:invite_id", h.Event.RevokeInvite)
		events.PATCH("/:id/quota", h.Event.SetQuota)
		events.DELETE("/:id/participants/:entity_id", h.Event.RemoveParticipant)
		events.POST("/:id/start", h.Event.StartEvent)
		events.POST("/:id/end", h.Event.EndEvent)
	}

	// Invitees.
	invites := v1.Group("/event-invites")
	invites.Use(cfg.AuthMiddleware)
	{
		invites.POST("/:invite_id/accept", h.Event.AcceptInvite)
		invites.POST("/:invite_id/decline", h.Event.DeclineInvite)
		links := invites.Group("/links")
		links.Use(cfg.RateLimiter.PerUser("event-invite-link-use", 30, time.Minute))
		links.GET("/:token", h.Event.PreviewInviteLink)
		links.POST("/:token/accept", h.Event.AcceptInviteLink)
	}
}
