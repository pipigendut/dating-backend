package services

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	wsmsg "github.com/pipigendut/dating-backend/internal/websocket/message"
	"gorm.io/gorm"
)

// fakeChatRepo holds a single conversation. Methods the chat service does not
// reach in these tests are left to the embedded nil interface.
type fakeChatRepo struct {
	repository.ChatRepository
	conv        *entities.Conversation
	matchID     uuid.UUID
	stored      []entities.Message
	created     int
	markedRead  int
	lastMessage *entities.Message
	blocked     bool
	blockedBy   uuid.UUID
}

// blocked locks the conversation, as a block between its two sides would;
// blockedBy is who made it.
// EventChatState: the fake's chats are not event chats.
func (r *fakeChatRepo) EventChatState(context.Context, uuid.UUID, uuid.UUID) (repository.EventChatState, error) {
	return repository.EventChatState{}, nil
}

func (r *fakeChatRepo) BlockStatus(_ context.Context, userID uuid.UUID, ids []uuid.UUID) (map[uuid.UUID]entities.ConversationBlock, error) {
	out := map[uuid.UUID]entities.ConversationBlock{}
	for _, id := range ids {
		out[id] = entities.ConversationBlock{Blocked: r.blocked, ByMe: r.blocked && userID == r.blockedBy}
	}
	return out, nil
}

func (r *fakeChatRepo) ConversationsAffectedByBlock(context.Context, uuid.UUID, uuid.UUID) ([]uuid.UUID, error) {
	if r.conv == nil {
		return nil, nil
	}
	return []uuid.UUID{r.conv.ID}, nil
}

func (r *fakeChatRepo) GetParticipantIDs(_ context.Context, conversationID uuid.UUID) ([]uuid.UUID, error) {
	if r.conv == nil || r.conv.ID != conversationID {
		return nil, nil
	}
	ids := make([]uuid.UUID, 0, len(r.conv.Participants))
	for _, p := range r.conv.Participants {
		ids = append(ids, p.UserID)
	}
	return ids, nil
}

func (r *fakeChatRepo) GetConversationByEntityID(_ context.Context, entityID uuid.UUID) (*entities.Conversation, error) {
	if r.conv == nil || r.matchID != entityID {
		return nil, gorm.ErrRecordNotFound
	}
	return r.conv, nil
}

func (r *fakeChatRepo) IsParticipant(_ context.Context, conversationID, userID uuid.UUID) (bool, error) {
	if r.conv == nil || r.conv.ID != conversationID {
		return false, nil
	}
	for _, p := range r.conv.Participants {
		if p.UserID == userID {
			return true, nil
		}
	}
	return false, nil
}

func (r *fakeChatRepo) CreateMessage(_ context.Context, m *entities.Message) error {
	r.created++
	r.lastMessage = m
	return nil
}

func (r *fakeChatRepo) UpdateConversationLastMessage(context.Context, uuid.UUID, uuid.UUID, time.Time) error {
	return nil
}

func (r *fakeChatRepo) MarkMessagesAsRead(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	r.markedRead++
	return nil
}

func (r *fakeChatRepo) GetConversationMessages(context.Context, uuid.UUID, int, int) ([]entities.Message, error) {
	return r.stored, nil
}

type fakeRedisRepo struct {
	repository.RedisRepository
	typingSet  int
	published  int
	publishErr error
	events     []interface{}
}

func (r *fakeRedisRepo) SetTyping(context.Context, uuid.UUID, uuid.UUID, bool) error {
	r.typingSet++
	return nil
}
func (r *fakeRedisRepo) IncrementUnreadCount(context.Context, uuid.UUID, uuid.UUID) (int, error) {
	return 1, nil
}
func (r *fakeRedisRepo) ResetUnreadCount(context.Context, uuid.UUID, uuid.UUID) error { return nil }
func (r *fakeRedisRepo) PublishEvent(_ context.Context, _ string, event interface{}) error {
	r.published++
	r.events = append(r.events, event)
	return r.publishErr
}

type fakeNotify struct{ NotificationService }

func (fakeNotify) TriggerChatNotification(context.Context, uuid.UUID, uuid.UUID) error { return nil }

// fakeBroadcaster records events handed straight to the local hub.
type fakeBroadcaster struct {
	sent []uuid.UUID
}

func (b *fakeBroadcaster) BroadcastEvent(_ wsmsg.WSEvent, targetUserID uuid.UUID) {
	b.sent = append(b.sent, targetUserID)
}

// fakeChatUsers is who sends: a name and a main photo on the public storage.
type fakeChatUsers struct{ repository.UserRepository }

func (fakeChatUsers) GetWithRelations(id uuid.UUID) (*entities.User, error) {
	u := &entities.User{FullName: "Rina", Photos: []entities.Photo{{IsMain: true, Media: &entities.Media{
		Storage: "pub", ObjectKey: "profile/rina.jpg", Status: entities.MediaStatusReady, Visibility: entities.MediaVisibilityPublic,
	}}}}
	u.ID = id
	return u, nil
}

type chatFixture struct {
	svc      ChatService
	repo     *fakeChatRepo
	redis    *fakeRedisRepo
	convID   uuid.UUID
	matchID  uuid.UUID
	member   uuid.UUID
	outsider uuid.UUID
	media    mediaFixture
	hub      *fakeBroadcaster
}

func newChatFixture() chatFixture {
	f := chatFixture{
		convID:   uuid.New(),
		matchID:  uuid.New(),
		member:   uuid.New(),
		outsider: uuid.New(),
	}
	conv := &entities.Conversation{
		Participants: []entities.ConversationParticipant{
			{ConversationID: f.convID, UserID: f.member},
			{ConversationID: f.convID, UserID: uuid.New()},
		},
	}
	conv.ID = f.convID
	f.repo = &fakeChatRepo{conv: conv, matchID: f.matchID, stored: []entities.Message{{Content: "hi"}}}
	f.redis = &fakeRedisRepo{}
	f.media = newMediaFixture()
	f.hub = &fakeBroadcaster{}
	f.svc = NewChatService(f.repo, fakeChatUsers{}, nil, f.redis, fakeNotify{}, f.hub, f.media.svc, nil, nil)
	return f
}

func TestSendMessage(t *testing.T) {
	ctx := context.Background()

	t.Run("participant can send", func(t *testing.T) {
		f := newChatFixture()
		if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeText, "hello", nil, nil); err != nil {
			t.Fatalf("SendMessage: %v", err)
		}
		if f.repo.created != 1 {
			t.Fatalf("messages created = %d, want 1", f.repo.created)
		}
	})

	t.Run("a chat locked by a block refuses new messages", func(t *testing.T) {
		f := newChatFixture()
		f.repo.blocked = true
		err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeText, "hello", nil, nil)
		if !errors.Is(err, ErrBlocked) {
			t.Fatalf("err = %v, want ErrBlocked", err)
		}
		if f.repo.created != 0 {
			t.Fatalf("messages created = %d, want 0", f.repo.created)
		}
	})

	t.Run("non-participant is rejected and nothing is stored", func(t *testing.T) {
		f := newChatFixture()
		err := f.svc.SendMessage(ctx, f.outsider, f.convID, entities.MessageTypeText, "hello", nil, nil)
		if !errors.Is(err, ErrNotConversationParticipant) {
			t.Fatalf("err = %v, want ErrNotConversationParticipant", err)
		}
		if f.repo.created != 0 {
			t.Fatalf("messages created = %d, want 0", f.repo.created)
		}
	})

	t.Run("unknown conversation returns an error instead of panicking", func(t *testing.T) {
		f := newChatFixture()
		err := f.svc.SendMessage(ctx, f.member, uuid.New(), entities.MessageTypeText, "hello", nil, nil)
		if !errors.Is(err, ErrConversationNotFound) {
			t.Fatalf("err = %v, want ErrConversationNotFound", err)
		}
		if f.repo.created != 0 {
			t.Fatalf("messages created = %d, want 0", f.repo.created)
		}
	})
}

func TestSendTypingEvent(t *testing.T) {
	ctx := context.Background()
	f := newChatFixture()

	if err := f.svc.SendTypingEvent(ctx, f.member, f.convID, true); err != nil {
		t.Fatalf("participant: %v", err)
	}
	if err := f.svc.SendTypingEvent(ctx, f.outsider, f.convID, true); !errors.Is(err, ErrNotConversationParticipant) {
		t.Fatalf("outsider err = %v, want ErrNotConversationParticipant", err)
	}
	if err := f.svc.SendTypingEvent(ctx, f.member, uuid.New(), true); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("unknown conversation err = %v, want ErrConversationNotFound", err)
	}
	if f.redis.typingSet != 1 {
		t.Fatalf("typing state set %d times, want 1", f.redis.typingSet)
	}
}

func TestSendReadReceipt(t *testing.T) {
	ctx := context.Background()
	f := newChatFixture()

	if err := f.svc.SendReadReceipt(ctx, f.member, f.convID, uuid.New()); err != nil {
		t.Fatalf("participant: %v", err)
	}
	if err := f.svc.SendReadReceipt(ctx, f.outsider, f.convID, uuid.New()); !errors.Is(err, ErrNotConversationParticipant) {
		t.Fatalf("outsider err = %v, want ErrNotConversationParticipant", err)
	}
	if err := f.svc.SendReadReceipt(ctx, f.member, uuid.New(), uuid.New()); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("unknown conversation err = %v, want ErrConversationNotFound", err)
	}
	if f.repo.markedRead != 1 {
		t.Fatalf("marked read %d times, want 1", f.repo.markedRead)
	}
}

func TestGetMessages(t *testing.T) {
	ctx := context.Background()
	f := newChatFixture()

	msgs, err := f.svc.GetMessages(ctx, f.member, f.convID, 50, 0)
	if err != nil || len(msgs) != 1 {
		t.Fatalf("participant: msgs = %d, err = %v; want 1 message", len(msgs), err)
	}

	msgs, err = f.svc.GetMessages(ctx, f.outsider, f.convID, 50, 0)
	if !errors.Is(err, ErrNotConversationParticipant) || len(msgs) != 0 {
		t.Fatalf("outsider: msgs = %d, err = %v; want no messages and ErrNotConversationParticipant", len(msgs), err)
	}
}

func TestGetConversationByMatchID(t *testing.T) {
	ctx := context.Background()
	f := newChatFixture()

	if conv, err := f.svc.GetConversationByMatchID(ctx, f.member, f.matchID); err != nil || conv == nil {
		t.Fatalf("participant: conv = %v, err = %v", conv, err)
	}
	if conv, err := f.svc.GetConversationByMatchID(ctx, f.outsider, f.matchID); !errors.Is(err, ErrNotConversationParticipant) || conv != nil {
		t.Fatalf("outsider: conv = %v, err = %v; want ErrNotConversationParticipant", conv, err)
	}
	if _, err := f.svc.GetConversationByMatchID(ctx, f.member, uuid.New()); !errors.Is(err, ErrConversationNotFound) {
		t.Fatalf("unknown match err = %v, want ErrConversationNotFound", err)
	}
}

func TestSendMessageValidatesShape(t *testing.T) {
	ctx := context.Background()
	someMedia := uuid.New()

	cases := []struct {
		name    string
		msgType entities.MessageType
		content string
		mediaID *uuid.UUID
	}{
		{"empty text", entities.MessageTypeText, "   ", nil},
		{"text with media", entities.MessageTypeText, "hi", &someMedia},
		{"image without media", entities.MessageTypeImage, "", nil},
		{"video without media", entities.MessageTypeVideo, "", nil},
		{"gif without a URL", entities.MessageTypeGif, "funny", nil},
		{"unknown type", entities.MessageType("sticker"), "x", nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture()
			err := f.svc.SendMessage(ctx, f.member, f.convID, tc.msgType, tc.content, nil, tc.mediaID)
			if !errors.Is(err, ErrInvalidMessage) {
				t.Fatalf("err = %v, want ErrInvalidMessage", err)
			}
			if f.repo.created != 0 {
				t.Fatal("an invalid message was stored")
			}
		})
	}

	t.Run("gif with its provider URL is accepted", func(t *testing.T) {
		f := newChatFixture()
		if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeGif, "https://static.klipy.com/a.gif", nil, nil); err != nil {
			t.Fatal(err)
		}
	})
}

func TestSendMessageWithAttachment(t *testing.T) {
	ctx := context.Background()

	t.Run("image message stores and claims the sender's media", func(t *testing.T) {
		f := newChatFixture()
		media := f.media.upload(t, &f.member, entities.MediaPurposeChatAttachment, "image/jpeg", jpegBytes)

		if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeImage, "", nil, &media.ID); err != nil {
			t.Fatal(err)
		}
		if f.repo.lastMessage == nil || f.repo.lastMessage.MediaID == nil || *f.repo.lastMessage.MediaID != media.ID {
			t.Fatalf("stored message = %+v, want it to reference media %s", f.repo.lastMessage, media.ID)
		}
		if f.media.repo.rows[media.ID].AttachedAt == nil {
			t.Fatal("the media was not marked as in use")
		}
	})

	t.Run("video message", func(t *testing.T) {
		f := newChatFixture()
		media := f.media.upload(t, &f.member, entities.MediaPurposeChatAttachment, "video/mp4", mp4Bytes)
		if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeVideo, "look", nil, &media.ID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a video cannot be sent as an image, nor an image as a video", func(t *testing.T) {
		f := newChatFixture()
		video := f.media.upload(t, &f.member, entities.MediaPurposeChatAttachment, "video/mp4", mp4Bytes)
		image := f.media.upload(t, &f.member, entities.MediaPurposeChatAttachment, "image/jpeg", jpegBytes)
		if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeImage, "", nil, &video.ID); !errors.Is(err, ErrInvalidMessage) {
			t.Fatalf("video as image err = %v, want ErrInvalidMessage", err)
		}
		if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeVideo, "", nil, &image.ID); !errors.Is(err, ErrInvalidMessage) {
			t.Fatalf("image as video err = %v, want ErrInvalidMessage", err)
		}
		if f.repo.created != 0 {
			t.Fatal("a mismatched attachment was stored")
		}
	})

	t.Run("someone else's upload cannot be sent", func(t *testing.T) {
		f := newChatFixture()
		other := uuid.New()
		media := f.media.upload(t, &other, entities.MediaPurposeChatAttachment, "image/jpeg", jpegBytes)
		if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeImage, "", nil, &media.ID); !errors.Is(err, ErrMediaForbidden) {
			t.Fatalf("err = %v, want ErrMediaForbidden", err)
		}
	})

	t.Run("a profile photo upload cannot be sent as a chat attachment", func(t *testing.T) {
		f := newChatFixture()
		media := f.media.upload(t, &f.member, entities.MediaPurposeProfilePhoto, "image/jpeg", jpegBytes)
		if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeImage, "", nil, &media.ID); !errors.Is(err, ErrInvalidMedia) {
			t.Fatalf("err = %v, want ErrInvalidMedia", err)
		}
	})

	t.Run("a non-participant's attachment is not claimed", func(t *testing.T) {
		f := newChatFixture()
		media := f.media.upload(t, &f.outsider, entities.MediaPurposeChatAttachment, "image/jpeg", jpegBytes)
		if err := f.svc.SendMessage(ctx, f.outsider, f.convID, entities.MessageTypeImage, "", nil, &media.ID); !errors.Is(err, ErrNotConversationParticipant) {
			t.Fatalf("err = %v, want ErrNotConversationParticipant", err)
		}
		if f.media.repo.rows[media.ID].AttachedAt != nil {
			t.Fatal("media was claimed for a message that was refused")
		}
	})
}

// plansFor stands in for subscriptions: the users whose plan has a feature.
type plansFor map[uuid.UUID]bool

func (p plansFor) HasFeature(_ context.Context, userID uuid.UUID, _ string) (bool, interface{}, error) {
	return p[userID], nil, nil
}

func TestPhotosAndVideosNeedAPlan(t *testing.T) {
	ctx := context.Background()
	f := newChatFixture()
	plans := plansFor{}
	f.svc.(*chatService).plans = plans
	media := f.media.upload(t, &f.member, entities.MediaPurposeChatAttachment, "image/jpeg", jpegBytes)

	if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeImage, "", nil, &media.ID); !errors.Is(err, ErrPhotosNeedPlan) {
		t.Fatalf("a photo without a plan: %v, want ErrPhotosNeedPlan", err)
	}
	if f.repo.lastMessage != nil {
		t.Fatal("the refused photo was stored")
	}
	if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeGif, "https://media.giphy.com/media/x/giphy.gif", nil, nil); err != nil {
		t.Fatalf("a GIF without a plan: %v (GIFs are for everyone)", err)
	}
	plans[f.member] = true
	if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeImage, "", nil, &media.ID); err != nil {
		t.Fatalf("a photo with the plan: %v", err)
	}
}

func TestEventsArePublishedOncePerRecipient(t *testing.T) {
	ctx := context.Background()
	f := newChatFixture() // two participants

	if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeText, "hello", nil, nil); err != nil {
		t.Fatal(err)
	}
	if f.redis.published != 2 {
		t.Fatalf("message published %d times, want once for each of the 2 participants", f.redis.published)
	}

	f.redis.published = 0
	if err := f.svc.SendTypingEvent(ctx, f.member, f.convID, true); err != nil {
		t.Fatal(err)
	}
	if f.redis.published != 1 {
		t.Fatalf("typing event published %d times, want once (not to the person typing)", f.redis.published)
	}
}

// With Redis unavailable the event must still reach sockets on this instance.
func TestDeliveryFallsBackToTheLocalHub(t *testing.T) {
	ctx := context.Background()

	for _, tc := range []struct {
		name       string
		publishErr error
		wantLocal  int
	}{
		{"published: the Redis listener delivers it, not a second direct send", nil, 0},
		{"publish failed: delivered directly", errors.New("redis down"), 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newChatFixture()
			f.redis.publishErr = tc.publishErr

			if err := f.svc.SendTypingEvent(ctx, f.member, f.convID, true); err != nil {
				t.Fatal(err)
			}
			if got := len(f.hub.sent); got != tc.wantLocal {
				t.Fatalf("direct local deliveries = %d, want %d", got, tc.wantLocal)
			}
			other := f.repo.conv.Participants[1].UserID
			if tc.wantLocal == 1 && f.hub.sent[0] != other {
				t.Fatalf("delivered to %s, want the other participant %s", f.hub.sent[0], other)
			}
		})
	}
}

func TestNotifyBlockChangeGivesEachParticipantTheirView(t *testing.T) {
	f := newChatFixture() // f.member and one other participant
	f.repo.blocked, f.repo.blockedBy = true, f.member

	f.svc.NotifyBlockChange(context.Background(), f.member, uuid.New())

	if len(f.redis.events) != 2 {
		t.Fatalf("published %d events, want one per participant (2)", len(f.redis.events))
	}
	byMe := 0
	for _, raw := range f.redis.events {
		env := raw.(struct {
			TargetUserID uuid.UUID     `json:"target_user_id"`
			Event        wsmsg.WSEvent `json:"event"`
		})
		if env.Event.Type != wsmsg.EventConversationBlock {
			t.Fatalf("event type = %s", env.Event.Type)
		}
		p := env.Event.Payload.(wsmsg.ConversationBlockPayload)
		if !p.IsBlocked || p.ConversationID != f.convID {
			t.Fatalf("payload = %+v, want the conversation locked", p)
		}
		if p.BlockedByMe != (env.TargetUserID == f.member) {
			t.Fatalf("blocked_by_me = %v for %s; only the blocker may unblock", p.BlockedByMe, env.TargetUserID)
		}
		if p.BlockedByMe {
			byMe++
		}
	}
	if byMe != 1 {
		t.Fatalf("%d recipients were told they made the block, want 1", byMe)
	}
}

// countingLimiter allows max hits per scope and subject (1000 for a scope not listed).
type countingLimiter struct {
	max  map[string]int
	hits map[string]int
}

func (l *countingLimiter) Allow(_ context.Context, scope, subject string) (bool, time.Duration) {
	if l.hits == nil {
		l.hits = map[string]int{}
	}
	max, ok := l.max[scope]
	if !ok {
		max = 1000
	}
	l.hits[scope+"/"+subject]++
	return l.hits[scope+"/"+subject] <= max, 7 * time.Second
}

func TestSendMessageRateLimit(t *testing.T) {
	ctx := context.Background()
	f := newChatFixture()
	limiter := &countingLimiter{max: map[string]int{"chat-message": 2}}
	f.svc = NewChatService(f.repo, fakeChatUsers{}, nil, f.redis, fakeNotify{}, f.hub, f.media.svc, limiter, nil)

	// A refused message (blocked) does not use up the allowance.
	f.repo.blocked = true
	if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeText, "hi", nil, nil); !errors.Is(err, ErrBlocked) {
		t.Fatalf("err = %v, want ErrBlocked", err)
	}
	f.repo.blocked = false

	for i := 0; i < 2; i++ {
		if err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeText, "hi", nil, nil); err != nil {
			t.Fatalf("message %d: %v", i+1, err)
		}
	}
	err := f.svc.SendMessage(ctx, f.member, f.convID, entities.MessageTypeText, "hi", nil, nil)
	var limited *TooManyMessagesError
	if !errors.Is(err, ErrTooManyMessages) || !errors.As(err, &limited) || limited.RetryAfter != 7*time.Second {
		t.Fatalf("third message: err = %v, want ErrTooManyMessages retrying after 7s", err)
	}
	if f.repo.created != 2 {
		t.Fatalf("messages stored = %d, want 2", f.repo.created)
	}
	if limiter.hits["chat-message-hour/"+f.member.String()] != 2 {
		t.Fatalf("hourly count = %d, want 2 (the refused one stops at the minute limit)", limiter.hits["chat-message-hour/"+f.member.String()])
	}

	// Typing indicators are not messages.
	for i := 0; i < 5; i++ {
		if err := f.svc.SendTypingEvent(ctx, f.member, f.convID, true); err != nil {
			t.Fatalf("typing: %v", err)
		}
	}
}

// A message arrives over the socket with what the message list shows: who
// sent it (name, photo) and its metadata (a GIF's size).
func TestSentMessageCarriesSenderAndMetadata(t *testing.T) {
	f := newChatFixture()
	meta := &entities.MessageMetadata{GifProvider: "klipy", ImageWidth: 320, ImageHeight: 180}
	if err := f.svc.SendMessage(context.Background(), f.member, f.convID, entities.MessageTypeText, "hello", meta, nil); err != nil {
		t.Fatal(err)
	}
	if len(f.redis.events) == 0 {
		t.Fatal("nothing was published")
	}
	out, _ := json.Marshal(f.redis.events[0])
	var got struct {
		Event struct {
			Payload struct {
				SenderName     string         `json:"sender_name"`
				SenderPhotoURL string         `json:"sender_photo_url"`
				Metadata       map[string]any `json:"metadata"`
			} `json:"payload"`
		} `json:"event"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	p := got.Event.Payload
	if p.SenderName != "Rina" || p.SenderPhotoURL != "https://cdn.test/profile/rina.jpg" || p.Metadata["image_width"] != float64(320) || p.Metadata["image_height"] != float64(180) {
		t.Fatalf("payload = %+v (from %s)", p, out)
	}
}
