package v1

import "github.com/gin-gonic/gin"

func registerEventRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	events := v1.Group("/events")
	events.Use(cfg.AuthMiddleware)
	{
		events.GET("", h.Event.EventsOverview)
		events.GET("/list", h.Event.ListEvents)
		events.GET("/cities", h.Event.EventCities)
		events.GET("/:id", h.Event.GetEvent)
		events.GET("/:id/participants", h.Event.ListParticipants)
		events.GET("/:id/participants/:entity_id", h.Event.GetParticipant)
		events.GET("/:id/participants/:entity_id/comments", h.Event.ListComments)
		events.GET("/:id/matches", h.Event.ListMatches)
		events.GET("/:id/chats", h.Event.ListChats)
		events.GET("/:id/results", h.Event.GetResults)

		// Requests to join (public events).
		request := cfg.RateLimiter.For("event-request")
		events.POST("/:id/requests", request, h.Event.RequestToJoin)
		events.DELETE("/:id/requests", request, h.Event.CancelRequest)

		// Participants.
		events.POST("/:id/participants/:entity_id/like", cfg.RateLimiter.For("event-like"), h.Event.LikeParticipant)
		events.DELETE("/:id/participants/:entity_id/like", cfg.RateLimiter.For("event-like"), h.Event.UnlikeParticipant)
		events.POST("/:id/participants/:entity_id/chat", cfg.RateLimiter.For("event-like"), h.Event.OpenChat)
		events.POST("/:id/participants/:entity_id/comments", cfg.RateLimiter.For("event-comment"), h.Event.AddComment)
		events.DELETE("/:id/comments/:comment_id", cfg.RateLimiter.For("event-comment-delete"), h.Event.DeleteComment)
		events.POST("/:id/comments/:comment_id/report", cfg.RateLimiter.For("report"), h.Event.ReportComment)

		// Organizers.
		events.POST("/:id/invites", cfg.RateLimiter.For("event-invite"), h.Event.InviteByUsername)
		events.GET("/:id/invites", h.Event.ListInvites)
		events.GET("/:id/requests", h.Event.ListRequests)
		events.GET("/:id/match-pairs", h.Event.ListMatchPairs)
		events.GET("/:id/share-link", h.Event.GetShareLink)
		events.GET("/:id/invite-code", h.Event.GetInviteCode)
		manage := cfg.RateLimiter.For("event-manage")
		events.POST("/:id/share-link", manage, h.Event.NewShareLink)
		events.POST("/:id/invite-code", manage, h.Event.NewInviteCode)
		events.POST("/:id/requests/decide", manage, h.Event.DecideRequests)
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
		answer := cfg.RateLimiter.For("event-invite-answer")
		invites.POST("/:invite_id/accept", answer, h.Event.AcceptInvite)
		invites.POST("/:invite_id/decline", answer, h.Event.DeclineInvite)
		// The share link: see the event, ask to join.
		links := invites.Group("/links")
		links.Use(cfg.RateLimiter.For("event-share-link"))
		links.GET("/:token", h.Event.PreviewShareLink)
		links.POST("/:token/request", h.Event.RequestByShareLink)
	}

	// Invite codes: typed in the app, they lead to a request to join.
	codes := v1.Group("/event-codes")
	codes.Use(cfg.AuthMiddleware, cfg.RateLimiter.For("event-code"))
	{
		codes.GET("/:code", h.Event.PreviewInviteCode)
		codes.POST("/:code/request", h.Event.RequestByInviteCode)
	}
}
