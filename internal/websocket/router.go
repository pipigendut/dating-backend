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

// RegisterRoutes registers the app's WebSocket: /ws carries chat events,
// notifications and presence.
func RegisterRoutes(rg *gin.RouterGroup, h *hub.Hub, chatSvc hub.ChatServiceInterface, presence hub.Presence) {
	rg.GET("/ws", handleWs(h, chatSvc, presence, handler.ServeWs))
}

func handleWs(h *hub.Hub, chatSvc hub.ChatServiceInterface, presence hub.Presence, srv func(*hub.Hub, hub.ChatServiceInterface, hub.Presence, http.ResponseWriter, *http.Request, uuid.UUID)) gin.HandlerFunc {
	return func(c *gin.Context) {
		userID, err := getUserID(c)
		if err != nil {
			c.JSON(http.StatusUnauthorized, gin.H{"error": err.Error()})
			return
		}
		srv(h, chatSvc, presence, c.Writer, c.Request, userID)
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
