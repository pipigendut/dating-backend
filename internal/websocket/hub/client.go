package hub

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
	"github.com/pipigendut/dating-backend/internal/websocket/message"
)

// ChatServiceInterface defines the methods the WS client needs from the chat service
type ChatServiceInterface interface {
	SendMessage(ctx context.Context, senderID, conversationID uuid.UUID, messageType entities.MessageType, content string, metadata *entities.MessageMetadata, mediaID *uuid.UUID) error
	SendTypingEvent(ctx context.Context, userID, conversationID uuid.UUID, isTyping bool) error
	SendReadReceipt(ctx context.Context, userID, conversationID, messageID uuid.UUID) error
}

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 512 * 1024
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     checkOrigin,
}

// checkOrigin decides whether a WebSocket handshake may proceed based on its
// Origin header. Requests without an Origin, or whose Origin is the server's
// own host (what native mobile clients send), are always allowed. Other
// origins must be listed in WS_ALLOWED_ORIGINS (comma-separated, "*" allows
// any). Outside production an unset WS_ALLOWED_ORIGINS allows any origin.
func checkOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if strings.EqualFold(u.Host, r.Host) {
		return true
	}

	allowed := strings.TrimSpace(os.Getenv("WS_ALLOWED_ORIGINS"))
	if allowed == "" {
		return os.Getenv("APP_ENV") != "production"
	}
	for _, a := range strings.Split(allowed, ",") {
		a = strings.TrimSpace(a)
		if a == "*" || strings.EqualFold(a, origin) {
			return true
		}
	}
	return false
}

// Upgrade upgrades an HTTP connection to a WebSocket connection.
// Exposed so the handler layer can call it without importing gorilla/websocket directly.
func Upgrade(w http.ResponseWriter, r *http.Request) (*websocket.Conn, error) {
	return upgrader.Upgrade(w, r, nil)
}

// RegisterClient creates a new Client, registers it with the Hub, and starts its pumps.
func RegisterClient(h *Hub, conn *websocket.Conn, chatSvc ChatServiceInterface, userID uuid.UUID) {
	client := &Client{
		hub:         h,
		conn:        conn,
		send:        make(chan []byte, 256),
		userID:      userID,
		chatService: chatSvc,
	}
	log.Printf("[WebSocket] New connection established for userID: %s", userID)
	h.register <- client
	go client.writePump()
	go client.readPump()
}

type Client struct {
	hub         *Hub
	conn        *websocket.Conn
	send        chan []byte
	userID      uuid.UUID
	chatService ChatServiceInterface
}

// readPump pumps messages from the WebSocket connection to the hub
func (c *Client) readPump() {
	defer func() {
		// A panic while handling one client's message must not take the
		// whole server down.
		if r := recover(); r != nil {
			log.Printf("[WebSocket] recovered from panic for userID %s: %v", c.userID, r)
		}
		c.hub.unregister <- c
		_ = c.conn.Close()
	}()
	c.conn.SetReadLimit(maxMessageSize)
	_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
	c.conn.SetPongHandler(func(string) error {
		_ = c.conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, raw, err := c.conn.ReadMessage()
		if err != nil {
			if websocket.IsUnexpectedCloseError(err, websocket.CloseGoingAway, websocket.CloseAbnormalClosure) {
				log.Printf("[WebSocket] unexpected close error: %v", err)
			}
			break
		}

		var event message.WSEvent
		if err := json.Unmarshal(raw, &event); err != nil {
			continue
		}

		// Connections without a chat service (notifications, presence) only
		// receive, and every chat event must name its conversation.
		if c.chatService == nil || event.ConversationID == nil {
			continue
		}

		ctx := context.Background()
		var handleErr error
		switch event.Type {
		case message.EventSendMessage:
			var payload message.SendMessagePayload
			payloadBytes, _ := json.Marshal(event.Payload)
			if err := json.Unmarshal(payloadBytes, &payload); err == nil {
				handleErr = c.chatService.SendMessage(ctx, c.userID, *event.ConversationID, entities.MessageType(payload.MessageType), payload.Content, nil, payload.MediaID)
			}
		case message.EventTypingStart:
			handleErr = c.chatService.SendTypingEvent(ctx, c.userID, *event.ConversationID, true)
		case message.EventTypingStop:
			handleErr = c.chatService.SendTypingEvent(ctx, c.userID, *event.ConversationID, false)
		case message.EventMessageRead:
			var payload message.ReadPayload
			payloadBytes, _ := json.Marshal(event.Payload)
			if err := json.Unmarshal(payloadBytes, &payload); err == nil {
				handleErr = c.chatService.SendReadReceipt(ctx, c.userID, *event.ConversationID, payload.MessageID)
			}
		}
		if handleErr != nil {
			log.Printf("[WebSocket] failed to handle %s event for userID %s: %v", event.Type, c.userID, handleErr)
			// A refused message would otherwise just never appear.
			if event.Type == message.EventSendMessage {
				c.reply(message.WSEvent{
					Type:           message.EventError,
					ConversationID: event.ConversationID,
					Payload:        sendErrorPayload(handleErr),
				})
			}
		}
	}
}

// reply sends an event to this connection only, without blocking the read
// loop if its buffer is full.
func (c *Client) reply(event message.WSEvent) {
	data, err := json.Marshal(event)
	if err != nil {
		return
	}
	select {
	case c.send <- data:
	default:
	}
}

// sendErrorPayload describes why a message was refused, without leaking
// internal errors.
func sendErrorPayload(err error) message.ErrorPayload {
	p := message.ErrorPayload{Request: message.EventSendMessage, Code: http.StatusInternalServerError, Message: "Message could not be sent"}
	switch {
	case errors.Is(err, services.ErrBlocked):
		p.Code, p.Reason, p.Message = http.StatusForbidden, "blocked", err.Error()
	case errors.Is(err, services.ErrTooManyMessages):
		p.Code, p.Reason, p.Message = http.StatusTooManyRequests, "rate_limited", "You are sending messages too fast. Please wait a moment."
		var limited *services.TooManyMessagesError
		if errors.As(err, &limited) {
			p.RetryAfter = int(limited.RetryAfter.Seconds()) + 1
		}
	case errors.Is(err, services.ErrEventChatClosed):
		p.Code, p.Reason, p.Message = http.StatusForbidden, "event_closed", err.Error()
	case errors.Is(err, services.ErrNotConversationParticipant):
		p.Code, p.Message = http.StatusForbidden, err.Error()
	case errors.Is(err, services.ErrConversationNotFound):
		p.Code, p.Message = http.StatusNotFound, err.Error()
	case errors.Is(err, services.ErrInvalidMessage), errors.Is(err, services.ErrMediaNotFound),
		errors.Is(err, services.ErrMediaForbidden), errors.Is(err, services.ErrMediaNotReady):
		p.Code, p.Message = http.StatusBadRequest, err.Error()
	}
	return p
}

// writePump pumps messages from the hub to the WebSocket connection
func (c *Client) writePump() {
	ticker := time.NewTicker(pingPeriod)
	defer func() {
		ticker.Stop()
		_ = c.conn.Close()
	}()

	for {
		select {
		case msg, ok := <-c.send:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				_ = c.conn.WriteMessage(websocket.CloseMessage, []byte{})
				return
			}
			w, err := c.conn.NextWriter(websocket.TextMessage)
			if err != nil {
				return
			}
			if _, err := w.Write(msg); err != nil {
				return
			}
			if err := w.Close(); err != nil {
				return
			}
		case <-ticker.C:
			_ = c.conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
