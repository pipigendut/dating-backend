package v1

import (
	"time"

	"github.com/gin-gonic/gin"

	// WebSocket Routes
	"github.com/pipigendut/dating-backend/internal/websocket"
)

func registerChatRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	chat := v1.Group("/chat")
	chat.Use(cfg.AuthMiddleware)
	{
		chat.GET("/conversations", h.Chat.GetConversations)
		chat.GET("/new-matches", h.Chat.GetNewMatches)
		chat.GET("/conversations/:id/messages", h.Chat.GetMessages)
		chat.GET("/conversations/match/:matchId", h.Chat.GetConversationByMatch)

		// Gifs
		gifs := chat.Group("/gifs")
		{
			// Each search calls the GIF provider, which has its own quota.
			gifSearch := cfg.RateLimiter.PerUser("gif-search", 60, time.Minute)
			gifs.GET("/search", gifSearch, h.Gif.Search)
			gifs.GET("/trending", gifSearch, h.Gif.Trending)
			gifs.POST("/send", h.Gif.SendGifMessage) // chat message limits apply (ChatService)
		}
	}

	// Register WebSocket routes (/ws, /ws/chat, /ws/notif, /ws/presence)
	websocket.RegisterRoutes(v1, cfg.ChatHub, cfg.ChatService)
}
