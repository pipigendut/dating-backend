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
		events.GET("/:id/participants/:entity_id", h.Event.GetParticipant)
		events.GET("/:id/participants/:entity_id/comments", h.Event.ListComments)
		events.GET("/:id/matches", h.Event.ListMatches)
		events.GET("/:id/results", h.Event.GetResults)

		// Participants.
		events.POST("/:id/participants/:entity_id/like", cfg.RateLimiter.PerUser("event-like", 120, time.Minute), h.Event.LikeParticipant)
		events.DELETE("/:id/participants/:entity_id/like", cfg.RateLimiter.PerUser("event-like", 120, time.Minute), h.Event.UnlikeParticipant)
		events.POST("/:id/participants/:entity_id/comments", cfg.RateLimiter.PerUser("event-comment", 30, time.Minute), h.Event.AddComment)
		events.DELETE("/:id/comments/:comment_id", cfg.RateLimiter.PerUser("event-comment-delete", 60, time.Minute), h.Event.DeleteComment)
		events.POST("/:id/comments/:comment_id/report", cfg.RateLimiter.PerUser("report", 10, time.Hour), h.Event.ReportComment)

		// Organizers.
		events.POST("/:id/invites", cfg.RateLimiter.PerUser("event-invite", 60, time.Hour), h.Event.InviteByEmail)
		events.POST("/:id/invite-links", cfg.RateLimiter.PerUser("event-invite-link", 60, time.Hour), h.Event.CreateInviteLink)
		events.GET("/:id/invites", h.Event.ListInvites)
		manage := cfg.RateLimiter.PerUser("event-manage", 60, time.Minute)
		events.DELETE("/:id/invites/:invite_id", manage, h.Event.RevokeInvite)
		events.PATCH("/:id/quota", manage, h.Event.SetQuota)
		events.DELETE("/:id/participants/:entity_id", manage, h.Event.RemoveParticipant)
		events.POST("/:id/start", manage, h.Event.StartEvent)
		events.POST("/:id/end", manage, h.Event.EndEvent)
	}

	// Invitees.
	invites := v1.Group("/event-invites")
	invites.Use(cfg.AuthMiddleware)
	{
		answer := cfg.RateLimiter.PerUser("event-invite-answer", 30, time.Minute)
		invites.POST("/:invite_id/accept", answer, h.Event.AcceptInvite)
		invites.POST("/:invite_id/decline", answer, h.Event.DeclineInvite)
		links := invites.Group("/links")
		links.Use(cfg.RateLimiter.PerUser("event-invite-link-use", 30, time.Minute))
		links.GET("/:token", h.Event.PreviewInviteLink)
		links.POST("/:token/accept", h.Event.AcceptInviteLink)
	}
}
