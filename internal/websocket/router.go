package websocket

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/websocket/handler"
	"github.com/pipigendut/dating-backend/internal/websocket/hub"
	"github.com/pipigendut/dating-backend/pkg/auth"
)

// RegisterRoutes registers all WebSocket routes.
func RegisterRoutes(rg *gin.RouterGroup, h *hub.Hub, chatSvc hub.ChatServiceInterface) {
	// Main entry point (chat) - legacy /ws path for compatibility
	rg.GET("/ws", handleWs(h, chatSvc, handler.ServeWs))

	// Explicitly named WS endpoints
	wsGroup := rg.Group("/ws")
	{
		wsGroup.GET("/chat", handleWs(h, chatSvc, handler.ServeWs))
		wsGroup.GET("/notif", func(c *gin.Context) {
			userID, err := getUserID(c)
			if err != nil {
				c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
				return
			}
			handler.ServeNotifWs(h, c.Writer, c.Request, userID)
		})
		wsGroup.GET("/presence", func(c *gin.Context) {
			userID, err := getUserID(c)
			if err != nil {
				c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
				return
			}
			handler.ServePresenceWs(h, c.Writer, c.Request, userID)
		})
	}
}

func handleWs(h *hub.Hub, chatSvc hub.ChatServiceInterface, srv func(*hub.Hub, hub.ChatServiceInterface, http.ResponseWriter, *http.Request, uuid.UUID)) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, err := getUserID(c)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}
		srv(h, chatSvc, c.Writer, c.Request, userID)
	}
}

// getUserID authenticates the handshake and returns the user the connection
// belongs to. The access token comes from the Authorization header, or from the
// "token" query parameter for browser clients, which cannot set headers on a
// WebSocket. The identity is never taken from client-supplied IDs.
func getUserID(c *gin.Context) (uuid.UUID, error) {
	token := c.Query("token")
	if h := c.GetHeader("Authorization"); strings.HasPrefix(h, "Bearer ") {
		token = strings.TrimPrefix(h, "Bearer ")
	}
	if token == "" {
		return uuid.Nil, errors.New("access token required")
	}

	claims, err := auth.ValidateToken(token)
	if err != nil {
		return uuid.Nil, errors.New("invalid or expired token")
	}
	return claims.UserID, nil
}
