package services

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/background/jobs"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// Disbanding a group that matched someone removes its matches; the chat of
// such a match must not block that.
func TestDisbandGroupWithAMatchedChat(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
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
	f := newSwipeFixture(t)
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
	if msgs, _ := chats.GetConversationMessages(ctx, fresh.ID, 50, nil); len(msgs) != 0 {
		t.Fatalf("the new chat shows %d old messages", len(msgs))
	}
}

func TestReportAfterUnmatchIncludesTheEndedChat(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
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
	f := newSwipeFixture(t)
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

// deleteAccount deletes u's account and runs its cleanup job.
func (f *swipeFixture) deleteAccount(u *entities.User) {
	f.t.Helper()
	users := NewUserService(impl.NewUserRepo(f.db), impl.NewJobRepository(f.db), nil, nil, nil, nil)
	if err := users.DeleteAccount(u.ID); err != nil {
		f.t.Fatal(err)
	}
	f.cleanUpAccount(u)
}

// cleanUpAccount runs the cleanup job of u's deleted account.
func (f *swipeFixture) cleanUpAccount(u *entities.User) {
	f.t.Helper()
	payload, _ := json.Marshal(jobs.UserCleanupPayload{UserID: u.ID})
	if err := jobs.NewUserCleanupHandler(f.db).ProcessTask(context.Background(), asynq.NewTask(jobs.TaskUserCleanup, payload)); err != nil {
		f.t.Fatalf("account cleanup: %v", err)
	}
}

func TestDeletedAccountChatsAreKeptForReports(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, bob, carol, dave, erin, zoe := f.user("alice"), f.user("bob"), f.user("carol"), f.user("dave"), f.user("erin"), f.user("zoe")
	chats := impl.NewChatRepository(f.db)

	// bob and alice chat directly.
	direct := f.chatWith(bob, alice, bob.EntityID, alice.EntityID, "pay me", "no", "you will regret it")
	// bob is in carol's group, which chats with dave; dave replies to bob.
	carolsGroup := f.group("carol & bob", carol, bob)
	groupChat := f.chatWith(carol, dave, carolsGroup.EntityID, dave.EntityID, "hi from carol", "hi dave here")
	bobsLine := &entities.Message{ConversationID: groupChat.ID, SenderID: bob.ID, Type: entities.MessageTypeText, Content: "bob says something nasty"}
	bobsLine.ID = uuid.New()
	if err := chats.CreateMessage(ctx, bobsLine); err != nil {
		t.Fatal(err)
	}
	reply := &entities.Message{ConversationID: groupChat.ID, SenderID: dave.ID, Type: entities.MessageTypeText, Content: "what?", ReplyToID: &bobsLine.ID}
	reply.ID = uuid.New()
	if err := chats.CreateMessage(ctx, reply); err != nil {
		t.Fatal(err)
	}
	// bob owns a group (with erin) that chats with zoe.
	bobsGroup := f.group("bob & erin", bob, erin)
	owned := f.chatWith(bob, zoe, bobsGroup.EntityID, zoe.EntityID, "hey zoe", "hi")

	f.deleteAccount(bob)

	// The direct chat ended: gone for alice, messages kept.
	if in, _ := chats.IsParticipant(ctx, direct.ID, alice.ID); in {
		t.Fatal("alice still has the chat with the deleted account")
	}
	if n := f.count("SELECT count(*) FROM messages WHERE conversation_id = ?", direct.ID); n != 3 {
		t.Fatalf("direct chat messages kept = %d, want 3", n)
	}
	// In carol's group chat, bob's message is hidden from the others but kept.
	shown, _ := chats.GetConversationMessages(ctx, groupChat.ID, 50, nil)
	for _, m := range shown {
		if m.SenderID == bob.ID {
			t.Fatal("the deleted account's message is still shown in the group chat")
		}
	}
	if len(shown) != 3 {
		t.Fatalf("group chat shows %d messages, want the 3 others", len(shown))
	}
	if n := f.count("SELECT count(*) FROM messages WHERE id = ?", bobsLine.ID); n != 1 {
		t.Fatal("the hidden message was deleted at once")
	}
	if in, _ := chats.IsParticipant(ctx, groupChat.ID, carol.ID); !in {
		t.Fatal("carol lost her group chat")
	}
	// bob's own group's chat with zoe ended, messages kept.
	if in, _ := chats.IsParticipant(ctx, owned.ID, zoe.ID); in {
		t.Fatal("zoe still has the chat with the deleted account's group")
	}
	if n := f.count("SELECT count(*) FROM messages WHERE conversation_id = ?", owned.ID); n != 2 {
		t.Fatalf("owned group chat messages kept = %d, want 2", n)
	}

	// alice can still report bob, with the chat as evidence.
	r := f.reports()
	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonHarassment}); err != nil {
		t.Fatal(err)
	}
	if got := f.reportsOn(bob.EntityID); len(got) != 1 || len(got[0].Evidence) != 3 || got[0].Evidence[2].Content != "you will regret it" {
		t.Fatalf("report on the deleted account = %+v", got)
	}
	// dave's report from the group chat includes bob's hidden message.
	if err := r.Report(ctx, dave.ID, ReportInput{EntityID: carolsGroup.EntityID, Reason: entities.ReportReasonHarassment, ConversationID: &groupChat.ID}); err != nil {
		t.Fatal(err)
	}
	ev := f.reportsOn(carolsGroup.EntityID)[0].Evidence
	found := false
	for _, m := range ev {
		found = found || m.Content == "bob says something nasty"
	}
	if !found {
		t.Fatalf("the hidden message is missing from the evidence: %+v", ev)
	}

	// After the retention everything of bob's goes; dave's reply stays.
	f.db.Exec("UPDATE messages SET deleted_at = now() - interval '31 days' WHERE id = ?", bobsLine.ID)
	f.db.Exec("UPDATE conversations SET deleted_at = now() - interval '31 days' WHERE id IN (?, ?)", direct.ID, owned.ID)
	cutoff := time.Now().Add(-entities.EndedChatRetention)
	if _, err := chats.PurgeDeletedMessages(ctx, cutoff, 100); err != nil {
		t.Fatalf("purging hidden messages: %v", err)
	}
	if _, err := chats.PurgeEndedConversations(ctx, cutoff, 100); err != nil {
		t.Fatal(err)
	}
	if n := f.count("SELECT count(*) FROM messages WHERE id = ? OR conversation_id IN (?, ?)", bobsLine.ID, direct.ID, owned.ID); n != 0 {
		t.Fatalf("%d messages of the deleted account survived the purge", n)
	}
	var kept entities.Message
	if err := f.db.First(&kept, "id = ?", reply.ID).Error; err != nil || kept.ReplyToID != nil {
		t.Fatalf("dave's reply after the purge: %+v, %v", kept.ReplyToID, err)
	}
}

func TestRecentEndedChatsListsWhoCanStillBeReported(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, bob, carol, dave, erin, zoe, old := f.user("alice"), f.user("bob"), f.user("carol"), f.user("dave"), f.user("erin"), f.user("zoe"), f.user("old")
	r := f.reports()

	f.chatWith(bob, alice, bob.EntityID, alice.EntityID, "hi")
	f.unmatch(bob, bob.EntityID, alice.EntityID) // bob unmatched alice
	f.chatWith(carol, alice, carol.EntityID, alice.EntityID, "hey")
	f.deleteAccount(carol)                                                   // carol deleted her account
	f.chatWith(dave, alice, dave.EntityID, alice.EntityID, "still chatting") // still open
	group := f.group("erin & zoe", erin, zoe)
	f.chatWith(erin, alice, group.EntityID, alice.EntityID, "hello from both")
	f.unmatch(alice, alice.EntityID, group.EntityID) // alice unmatched a group
	gone := f.chatWith(old, alice, old.EntityID, alice.EntityID, "long ago")
	f.unmatch(old, old.EntityID, alice.EntityID)
	f.db.Exec("UPDATE conversations SET deleted_at = now() - interval '31 days' WHERE id = ?", gone.ID)

	list, err := r.RecentEndedChats(ctx, alice.ID)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]bool{}
	for _, p := range list {
		byName[p.Name] = true
		switch p.Name {
		case "bob":
			if p.EntityID != bob.EntityID || p.EntityType != "user" || p.AccountDeleted || p.Reported {
				t.Errorf("bob = %+v", p)
			}
		case impl.DeletedUserName:
			if !p.AccountDeleted || p.EntityID != carol.EntityID {
				t.Errorf("carol should show as a deleted account: %+v", p)
			}
		case "erin & zoe":
			if p.EntityType != "group" || p.EntityID != group.EntityID {
				t.Errorf("group = %+v", p)
			}
		}
	}
	if len(list) != 3 || !byName["bob"] || !byName[impl.DeletedUserName] || !byName["erin & zoe"] {
		t.Fatalf("alice's ended chats = %+v; want bob, carol (now a deleted user) and the group (not dave: still open; not old: past 30 days)", list)
	}

	// Each can be reported, with the ended chat attached; then shows as reported.
	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: carol.EntityID, Reason: entities.ReportReasonHarassment}); err != nil {
		t.Fatal(err)
	}
	if got := f.reportsOn(carol.EntityID); len(got) != 1 || len(got[0].Evidence) != 1 {
		t.Fatalf("report on carol = %+v", got)
	}
	list, _ = r.RecentEndedChats(ctx, alice.ID)
	for _, p := range list {
		if p.EntityID == carol.EntityID && !p.Reported {
			t.Fatal("carol is not marked as reported")
		}
	}

	// It works from both sides: bob sees alice.
	if list, _ := r.RecentEndedChats(ctx, bob.ID); len(list) != 1 || list[0].EntityID != alice.EntityID {
		t.Fatalf("bob's ended chats = %+v", list)
	}
	// A member of the group sees alice too.
	if list, _ := r.RecentEndedChats(ctx, zoe.ID); len(list) != 1 || list[0].EntityID != alice.EntityID {
		t.Fatalf("zoe's ended chats = %+v", list)
	}
}

// Deleting the account that owns a group deletes the group, not the reports
// on it.
func TestReportOnAGroupSurvivesItsOwnersAccountDeletion(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, erin, zoe := f.user("alice"), f.user("erin"), f.user("zoe")
	group := f.group("erin & zoe", erin, zoe)
	if err := f.reports().Report(ctx, alice.ID, ReportInput{EntityID: group.EntityID, Reason: entities.ReportReasonScam}); err != nil {
		t.Fatal(err)
	}
	f.deleteAccount(erin)
	got := f.reportsOn(group.EntityID)
	if len(got) != 1 || got[0].TargetName != "erin & zoe" || len(got[0].TargetUserIDs) != 2 {
		t.Fatalf("reports on the group after its owner deleted their account = %+v", got)
	}
	if n := f.count("SELECT count(*) FROM entities WHERE id = ?", group.EntityID); n != 0 {
		t.Fatal("test setup: the group's entity should be gone")
	}
}
