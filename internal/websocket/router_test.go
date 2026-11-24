package websocket

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	gws "github.com/gorilla/websocket"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/websocket/hub"
	"github.com/pipigendut/dating-backend/pkg/auth"
)

type fakeRedis struct{ repository.RedisRepository }

func (fakeRedis) SetUserOnline(context.Context, uuid.UUID) error  { return nil }
func (fakeRedis) SetUserOffline(context.Context, uuid.UUID) error { return nil }

type sentMessage struct {
	senderID       uuid.UUID
	conversationID uuid.UUID
	messageType    entities.MessageType
	content        string
	mediaID        *uuid.UUID
}

// fakeChat records the messages the WebSocket client hands to the chat service.
type fakeChat struct{ sent chan sentMessage }

func (f *fakeChat) SendMessage(_ context.Context, senderID, conversationID uuid.UUID, messageType entities.MessageType, content string, _ *entities.MessageMetadata, mediaID *uuid.UUID) error {
	f.sent <- sentMessage{senderID, conversationID, messageType, content, mediaID}
	return nil
}
func (f *fakeChat) SendTypingEvent(context.Context, uuid.UUID, uuid.UUID, bool) error { return nil }
func (f *fakeChat) SendReadReceipt(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}

func newTestServer(t *testing.T) (wsBase string, chat *fakeChat) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	h := hub.NewHub(fakeRedis{})
	ctx, cancel := context.WithCancel(context.Background())
	go h.Run(ctx)

	chat = &fakeChat{sent: make(chan sentMessage, 8)}
	r := gin.New()
	RegisterRoutes(r.Group("/api/v1"), h, chat)

	srv := httptest.NewServer(r)
	t.Cleanup(func() {
		srv.Close()
		cancel()
	})
	return "ws" + strings.TrimPrefix(srv.URL, "http") + "/api/v1", chat
}

func mustToken(t *testing.T, userID uuid.UUID) string {
	t.Helper()
	token, err := auth.GenerateToken(userID)
	if err != nil {
		t.Fatalf("GenerateToken: %v", err)
	}
	return token
}

func TestHandshakeRequiresValidToken(t *testing.T) {
	wsBase, _ := newTestServer(t)
	victim := uuid.New()

	cases := []struct {
		name   string
		url    string
		header http.Header
	}{
		{"no credentials", wsBase + "/ws", nil},
		{"user_id alone no longer identifies the caller", wsBase + "/ws?user_id=" + victim.String(), nil},
		{"garbage token in header", wsBase + "/ws", http.Header{"Authorization": {"Bearer not-a-jwt"}}},
		{"garbage token in query", wsBase + "/ws?token=not-a-jwt", nil},
		{"notif endpoint", wsBase + "/ws/notif?user_id=" + victim.String(), nil},
		{"presence endpoint", wsBase + "/ws/presence?user_id=" + victim.String(), nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			conn, resp, err := gws.DefaultDialer.Dial(tc.url, tc.header)
			if err == nil {
				_ = conn.Close()
				t.Fatal("handshake succeeded, want it rejected")
			}
			if resp == nil || resp.StatusCode != http.StatusUnauthorized {
				t.Fatalf("response = %v, want 401", resp)
			}
		})
	}
}

func TestIdentityComesFromToken(t *testing.T) {
	for _, viaQuery := range []bool{false, true} {
		name := "header"
		if viaQuery {
			name = "query"
		}
		t.Run(name, func(t *testing.T) {
			wsBase, chat := newTestServer(t)
			me, victim := uuid.New(), uuid.New()
			token := mustToken(t, me)

			// user_id still names someone else; it must be ignored.
			url := wsBase + "/ws?user_id=" + victim.String()
			var header http.Header
			if viaQuery {
				url += "&token=" + token
			} else {
				header = http.Header{"Authorization": {"Bearer " + token}}
			}

			conn, _, err := gws.DefaultDialer.Dial(url, header)
			if err != nil {
				t.Fatalf("dial: %v", err)
			}
			defer func() { _ = conn.Close() }()

			convID := uuid.New()
			// An event without conversation_id used to crash the whole process.
			writeJSON(t, conn, `{"type":"SEND_MESSAGE","payload":{"content":"no conversation","message_type":"text"}}`)
			writeJSON(t, conn, `{"type":"TYPING_START","payload":{}}`)
			writeJSON(t, conn, `{"type":"SEND_MESSAGE","conversation_id":"`+convID.String()+`","payload":{"content":"hello","message_type":"text"}}`)

			select {
			case got := <-chat.sent:
				if got.senderID != me {
					t.Fatalf("sender = %s, want the token's user %s", got.senderID, me)
				}
				if got.conversationID != convID || got.content != "hello" {
					t.Fatalf("got %+v, want the message for conversation %s", got, convID)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("the valid message was never delivered; the connection did not survive the malformed events")
			}
		})
	}
}

// Notification and presence connections have no chat service. A chat event
// sent over one used to dereference nil and crash the server.
func TestChatEventOnNotifConnectionIsIgnored(t *testing.T) {
	wsBase, _ := newTestServer(t)
	header := http.Header{"Authorization": {"Bearer " + mustToken(t, uuid.New())}}

	conn, _, err := gws.DefaultDialer.Dial(wsBase+"/ws/notif", header)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()

	pong := make(chan struct{}, 1)
	conn.SetPongHandler(func(string) error {
		pong <- struct{}{}
		return nil
	})
	go func() {
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}()

	writeJSON(t, conn, `{"type":"SEND_MESSAGE","conversation_id":"`+uuid.NewString()+`","payload":{"content":"x","message_type":"text"}}`)
	if err := conn.WriteControl(gws.PingMessage, nil, time.Now().Add(time.Second)); err != nil {
		t.Fatalf("ping: %v", err)
	}

	select {
	case <-pong:
	case <-time.After(3 * time.Second):
		t.Fatal("no pong: the server dropped the connection after the chat event")
	}
}

func writeJSON(t *testing.T, conn *gws.Conn, payload string) {
	t.Helper()
	if err := conn.WriteMessage(gws.TextMessage, []byte(payload)); err != nil {
		t.Fatalf("write: %v", err)
	}
}

// An image message carries the id of its uploaded media in the payload.
func TestSendMessageForwardsMediaID(t *testing.T) {
	wsBase, chat := newTestServer(t)
	header := http.Header{"Authorization": {"Bearer " + mustToken(t, uuid.New())}}

	conn, _, err := gws.DefaultDialer.Dial(wsBase+"/ws", header)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer func() { _ = conn.Close() }()

	convID, mediaID := uuid.New(), uuid.New()
	writeJSON(t, conn, `{"type":"SEND_MESSAGE","conversation_id":"`+convID.String()+`","payload":{"content":"","message_type":"image","media_id":"`+mediaID.String()+`"}}`)

	select {
	case got := <-chat.sent:
		if got.messageType != entities.MessageTypeImage || got.mediaID == nil || *got.mediaID != mediaID {
			t.Fatalf("got %+v, want an image message with media %s", got, mediaID)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("the message was never delivered")
	}
}
