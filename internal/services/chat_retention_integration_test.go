package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// Disbanding a group that matched someone removes its matches; the chat of
// such a match must not block that.
func TestDisbandGroupWithAMatchedChat(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t, 100)
	alice, erin, bob := f.user("alice"), f.user("erin"), f.user("bob")
	group := f.group("alice & erin", alice, erin)
	if _, err := f.swipe(alice, group.EntityID, bob.EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatal(err)
	}
	if m, err := f.swipe(bob, bob.EntityID, group.EntityID, entities.SwipeDirectionLike); err != nil || m == nil {
		t.Fatalf("match: %v, %v", m, err)
	}
	if n := f.count("SELECT count(*) FROM conversations c JOIN matches m ON m.id = c.entity_id WHERE m.entity1_id = ? OR m.entity2_id = ?", group.EntityID, group.EntityID); n != 1 {
		t.Fatalf("conversations of the group's match = %d, want 1", n)
	}

	if err := impl.NewGroupRepository(f.db).DisbandGroup(ctx, group.ID, group.EntityID); err != nil {
		t.Fatalf("disbanding the group: %v", err)
	}
	if n := f.matches(group.EntityID, bob.EntityID); n != 0 {
		t.Fatalf("the group's match survived (%d)", n)
	}
}

// chatWith matches a and b (as themselves or through a group) and writes
// messages from both; it returns the conversation.
func (f *swipeFixture) chatWith(a, b *entities.User, aSide, bSide uuid.UUID, texts ...string) *entities.Conversation {
	f.t.Helper()
	ctx := context.Background()
	if _, err := f.swipe(a, aSide, bSide, entities.SwipeDirectionLike); err != nil {
		f.t.Fatal(err)
	}
	if m, err := f.swipe(b, bSide, aSide, entities.SwipeDirectionLike); err != nil || m == nil {
		f.t.Fatalf("match: %v, %v", m, err)
	}
	chats := impl.NewChatRepository(f.db)
	conv, err := chats.GetConversationByEntityID(ctx, f.matchID(aSide, bSide))
	if err != nil {
		f.t.Fatal(err)
	}
	for i, text := range texts {
		sender := a
		if i%2 == 1 {
			sender = b
		}
		m := &entities.Message{ConversationID: conv.ID, SenderID: sender.ID, Type: entities.MessageTypeText, Content: text}
		m.ID = uuid.New()
		m.CreatedAt = time.Now().Add(time.Duration(i-len(texts)) * time.Minute)
		if err := chats.CreateMessage(ctx, m); err != nil {
			f.t.Fatal(err)
		}
	}
	return conv
}

func (f *swipeFixture) unmatch(by *entities.User, from, to uuid.UUID) {
	f.t.Helper()
	if err := f.svc.DeleteMatch(context.Background(), by.ID, from, to); err != nil {
		f.t.Fatalf("unmatch: %v", err)
	}
}

func TestUnmatchEndsTheChatButKeepsItsMessages(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t, 100)
	alice, bob := f.user("alice"), f.user("bob")
	conv := f.chatWith(alice, bob, alice.EntityID, bob.EntityID, "hi", "pay me or else")
	chats := impl.NewChatRepository(f.db)

	f.unmatch(bob, bob.EntityID, alice.EntityID)

	// Gone for both: no participants, hidden from every chat query.
	for _, u := range []*entities.User{alice, bob} {
		if in, err := chats.IsParticipant(ctx, conv.ID, u.ID); err != nil || in {
			t.Fatalf("%s is still in the ended chat (%v)", u.FullName, err)
		}
		if list, _ := chats.GetUserConversations(ctx, u.ID, 50, nil); len(list) != 0 {
			t.Fatalf("%s still lists %d chats", u.FullName, len(list))
		}
	}
	if _, err := chats.GetConversationByID(ctx, conv.ID); err == nil {
		t.Fatal("the ended chat can still be loaded")
	}
	// But its messages are kept, with the two sides recorded.
	if n := f.count("SELECT count(*) FROM messages WHERE conversation_id = ?", conv.ID); n != 2 {
		t.Fatalf("messages after unmatch = %d, want 2", n)
	}
	var ended entities.Conversation
	if err := f.db.Unscoped().First(&ended, "id = ?", conv.ID).Error; err != nil {
		t.Fatal(err)
	}
	sides := map[uuid.UUID]bool{}
	if ended.EndedEntity1ID != nil {
		sides[*ended.EndedEntity1ID] = true
	}
	if ended.EndedEntity2ID != nil {
		sides[*ended.EndedEntity2ID] = true
	}
	if ended.DeletedAt == nil || ended.EntityID != nil || !sides[alice.EntityID] || !sides[bob.EntityID] {
		t.Fatalf("ended chat = %+v", ended)
	}

	// Matching again starts a new, empty chat; the old messages stay out of it.
	fresh := f.chatWith(alice, bob, alice.EntityID, bob.EntityID)
	if fresh.ID == conv.ID {
		t.Fatal("matching again revived the ended chat")
	}
	if msgs, _ := chats.GetConversationMessages(ctx, fresh.ID, 50, 0); len(msgs) != 0 {
		t.Fatalf("the new chat shows %d old messages", len(msgs))
	}
}

func TestReportAfterUnmatchIncludesTheEndedChat(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t, 100)
	alice, bob, erin, zoe := f.user("alice"), f.user("bob"), f.user("erin"), f.user("zoe")
	f.chatWith(bob, alice, bob.EntityID, alice.EntityID, "send money", "no", "or I post your photos")
	f.unmatch(bob, bob.EntityID, alice.EntityID)
	r := f.reports()

	// alice reports bob from his profile, without a chat: the ended chat is found.
	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonScam}); err != nil {
		t.Fatal(err)
	}
	got := f.reportsOn(bob.EntityID)
	if len(got) != 1 || got[0].ConversationID == nil || len(got[0].Evidence) != 3 || got[0].Evidence[2].Content != "or I post your photos" {
		t.Fatalf("report = %+v", got)
	}

	// Someone who never chatted with bob gets no evidence.
	if err := r.Report(ctx, zoe.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonFakeProfile}); err != nil {
		t.Fatal(err)
	}
	for _, rep := range f.reportsOn(bob.EntityID) {
		if rep.ReporterUserID == zoe.ID && (rep.ConversationID != nil || len(rep.Evidence) != 0) {
			t.Fatalf("zoe's report has someone else's chat: %+v", rep)
		}
	}

	// Through a group: erin's group matched bob, then unmatched.
	group := f.group("erin & zoe", erin, zoe)
	f.chatWith(erin, bob, group.EntityID, bob.EntityID, "hello both", "creepy text")
	f.unmatch(erin, group.EntityID, bob.EntityID)
	if err := r.Report(ctx, erin.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonHarassment}); err != nil {
		t.Fatal(err)
	}
	for _, rep := range f.reportsOn(bob.EntityID) {
		if rep.ReporterUserID == erin.ID && (len(rep.Evidence) != 2 || rep.Evidence[1].Content != "creepy text") {
			t.Fatalf("erin's report evidence = %+v", rep.Evidence)
		}
	}
}

func TestEndedChatsArePurgedAfterTheRetention(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t, 100)
	alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
	old := f.chatWith(alice, bob, alice.EntityID, bob.EntityID, "old chat")
	recent := f.chatWith(alice, carol, alice.EntityID, carol.EntityID, "recent chat")
	f.unmatch(alice, alice.EntityID, bob.EntityID)
	f.unmatch(alice, alice.EntityID, carol.EntityID)
	r := f.reports()

	// alice reports bob while the chat is still kept.
	if err := r.Report(ctx, bob.ID, ReportInput{EntityID: alice.EntityID, Reason: entities.ReportReasonHarassment}); err != nil {
		t.Fatal(err)
	}

	// The chat with bob ended 31 days ago.
	f.db.Exec("UPDATE conversations SET deleted_at = now() - interval '31 days' WHERE id = ?", old.ID)

	// Past the retention it is no longer evidence for a new report...
	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonScam}); err != nil {
		t.Fatal(err)
	}
	for _, rep := range f.reportsOn(bob.EntityID) {
		if rep.ReporterUserID == alice.ID && len(rep.Evidence) != 0 {
			t.Fatalf("a chat past the retention was attached: %+v", rep.Evidence)
		}
	}

	// ...and the purge deletes it, not the recent one.
	n, err := impl.NewChatRepository(f.db).PurgeEndedConversations(ctx, time.Now().Add(-entities.EndedChatRetention), 100)
	if err != nil || n < 1 {
		t.Fatalf("purged %d, %v", n, err)
	}
	if c := f.count("SELECT count(*) FROM conversations WHERE id = ?", old.ID); c != 0 {
		t.Fatal("the old chat was not purged")
	}
	if c := f.count("SELECT count(*) FROM messages WHERE conversation_id = ?", old.ID); c != 0 {
		t.Fatal("the old chat's messages were not purged")
	}
	if c := f.count("SELECT count(*) FROM messages WHERE conversation_id = ?", recent.ID); c != 1 {
		t.Fatal("the recent ended chat was purged")
	}
	// A report filed earlier keeps its own copy.
	for _, rep := range f.reportsOn(alice.EntityID) {
		if rep.ConversationID != nil || len(rep.Evidence) != 1 || rep.Evidence[0].Content != "old chat" {
			t.Fatalf("report after the purge = %+v", rep)
		}
	}
}
