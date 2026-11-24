package hub

import (
	"context"
	"encoding/json"
	"log"
	"sync"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/websocket/message"
	"github.com/redis/go-redis/v9"
)

// Hub maintains the set of active WebSocket clients and broadcasts messages to them.
//
// A user can have several connections at once: more than one device, the chat,
// notification and presence sockets, or a new connection opened before the old
// one has finished closing. Each connection is tracked on its own, so removing
// one never affects another.
type Hub struct {
	clients    map[uuid.UUID]map[*Client]struct{}
	register   chan *Client
	unregister chan *Client
	mu         sync.RWMutex
	redisRepo  repository.RedisRepository
}

func NewHub(redisRepo repository.RedisRepository) *Hub {
	return &Hub{
		clients:    make(map[uuid.UUID]map[*Client]struct{}),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		redisRepo:  redisRepo,
	}
}

// Run is the main event loop for the Hub. It must be started in a goroutine.
func (h *Hub) Run(ctx context.Context) {
	for {
		select {
		case client := <-h.register:
			// The user comes online with their first connection.
			if h.add(client) {
				if err := h.redisRepo.SetUserOnline(ctx, client.userID); err != nil {
					log.Printf("[WebSocket] failed to mark userID %s online: %v", client.userID, err)
				}
			}

		case client := <-h.unregister:
			// ...and goes offline only when their last connection is gone.
			if h.remove(client) {
				if err := h.redisRepo.SetUserOffline(ctx, client.userID); err != nil {
					log.Printf("[WebSocket] failed to mark userID %s offline: %v", client.userID, err)
				}
			}

		case <-ctx.Done():
			return
		}
	}
}

// add tracks a connection and reports whether it is the user's first.
func (h *Hub) add(client *Client) (first bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	conns := h.clients[client.userID]
	if conns == nil {
		conns = make(map[*Client]struct{})
		h.clients[client.userID] = conns
	}
	conns[client] = struct{}{}
	return len(conns) == 1
}

// remove stops tracking a connection and reports whether it was the user's
// last. Removing a connection that is not tracked (already removed) is a no-op,
// so its send channel is closed exactly once.
func (h *Hub) remove(client *Client) (last bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	conns := h.clients[client.userID]
	if _, ok := conns[client]; !ok {
		return false
	}
	delete(conns, client)
	close(client.send)
	if len(conns) == 0 {
		delete(h.clients, client.userID)
		return true
	}
	return false
}

// BroadcastEvent sends a WSEvent to every connection of a user.
func (h *Hub) BroadcastEvent(event message.WSEvent, targetUserID uuid.UUID) {
	data, err := json.Marshal(event)
	if err != nil {
		return
	}

	// Sending happens under the read lock so a connection's channel cannot be
	// closed (remove takes the write lock) between the lookup and the send.
	var stuck []*Client
	h.mu.RLock()
	for client := range h.clients[targetUserID] {
		select {
		case client.send <- data:
		default:
			// The connection is not draining its buffer. Never block the
			// sender on it; drop it instead.
			stuck = append(stuck, client)
		}
	}
	h.mu.RUnlock()

	for _, client := range stuck {
		log.Printf("[WebSocket] dropping stuck connection of userID %s", client.userID)
		if client.conn != nil {
			// Closing the socket makes its read pump exit and unregister it.
			_ = client.conn.Close()
		}
	}
}

// DisconnectUser forcefully disconnects every connection of a user.
func (h *Hub) DisconnectUser(userID uuid.UUID) {
	h.mu.RLock()
	clients := make([]*Client, 0, len(h.clients[userID]))
	for client := range h.clients[userID] {
		clients = append(clients, client)
	}
	h.mu.RUnlock()

	for _, client := range clients {
		h.unregister <- client
	}
}

// ConnectionCount reports how many connections a user currently has.
func (h *Hub) ConnectionCount(userID uuid.UUID) int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients[userID])
}

// ListenToRedisPubSub subscribes to the Redis chat:events channel and
// broadcasts incoming events to locally connected clients
func (h *Hub) ListenToRedisPubSub(ctx context.Context, rdb *redis.Client) {
	pubsub := rdb.Subscribe(ctx, "chat:events")
	defer func() { _ = pubsub.Close() }()

	ch := pubsub.Channel()
	for msg := range ch {
		var payload struct {
			TargetUserID uuid.UUID       `json:"target_user_id"`
			Event        message.WSEvent `json:"event"`
		}
		if err := json.Unmarshal([]byte(msg.Payload), &payload); err == nil {
			h.BroadcastEvent(payload.Event, payload.TargetUserID)
		}
	}
}
