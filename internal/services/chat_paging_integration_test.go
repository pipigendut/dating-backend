package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// Pages of messages go back by the message before them, so every message
// is on exactly one page: with messages sent at the same instant, and with
// new ones arriving while older pages are read.
func TestMessagePagesByCursor(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	conv := f.chatWith(alice, bob, alice.EntityID, bob.EntityID)
	chats := impl.NewChatRepository(f.db)

	// 7 messages, the middle three at the very same time.
	at := time.Now().Add(-time.Hour).Truncate(time.Second)
	offsets := []time.Duration{0, time.Minute, 2 * time.Minute, 2 * time.Minute, 2 * time.Minute, 3 * time.Minute, 4 * time.Minute}
	for i, d := range offsets {
		m := &entities.Message{ConversationID: conv.ID, SenderID: alice.ID, Type: entities.MessageTypeText, Content: string(rune('a' + i))}
		m.ID = uuid.New()
		m.CreatedAt = at.Add(d)
		if err := chats.CreateMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}

	seen := map[uuid.UUID]bool{}
	var before *uuid.UUID
	pages := 0
	for {
		page, err := chats.GetConversationMessages(ctx, conv.ID, 2, before)
		if err != nil {
			t.Fatal(err)
		}
		if pages == 0 {
			// A new message arrives after the first page: later pages are not shifted.
			m := &entities.Message{ConversationID: conv.ID, SenderID: bob.ID, Type: entities.MessageTypeText, Content: "new"}
			m.ID = uuid.New()
			m.CreatedAt = time.Now()
			if err := chats.CreateMessage(ctx, m); err != nil {
				t.Fatal(err)
			}
		}
		pages++
		for _, m := range page {
			if seen[m.ID] {
				t.Fatalf("message %q on two pages", m.Content)
			}
			seen[m.ID] = true
		}
		if len(page) < 2 {
			break
		}
		before = &page[len(page)-1].ID
	}
	if len(seen) != len(offsets) || pages != 4 {
		t.Fatalf("read %d messages in %d pages, want %d in 4", len(seen), pages, len(offsets))
	}

	// A message of another conversation gives no page.
	stranger := uuid.New()
	if page, err := chats.GetConversationMessages(ctx, conv.ID, 2, &stranger); err != nil || len(page) != 0 {
		t.Fatalf("page before an unknown message = %d, %v", len(page), err)
	}
}
