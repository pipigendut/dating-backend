package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

func (f *swipeFixture) reports() *ReportService {
	return NewReportService(impl.NewReportRepository(f.db), impl.NewEntityRepository(f.db), f.blocks())
}

func (f *swipeFixture) reportsOn(entityID uuid.UUID) []entities.UserReport {
	f.t.Helper()
	var out []entities.UserReport
	if err := f.db.Where("reported_entity_id = ?", entityID).Order("created_at").Find(&out).Error; err != nil {
		f.t.Fatal(err)
	}
	return out
}

func TestReportValidation(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	group := f.group("alice & bob", alice, bob)
	r := f.reports()

	for name, tc := range map[string]struct {
		in   ReportInput
		want error
	}{
		"unknown reason":        {ReportInput{EntityID: bob.EntityID, Reason: "rude"}, ErrInvalidReport},
		"other without details": {ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonOther, Details: "  "}, ErrInvalidReport},
		"details too long":      {ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonScam, Details: strings.Repeat("é", MaxReportDetails+1)}, ErrInvalidReport},
		"yourself":              {ReportInput{EntityID: alice.EntityID, Reason: entities.ReportReasonScam}, ErrCannotReportSelf},
		"your own group":        {ReportInput{EntityID: group.EntityID, Reason: entities.ReportReasonScam}, ErrCannotReportSelf},
		"no such user or group": {ReportInput{EntityID: uuid.New(), Reason: entities.ReportReasonScam}, ErrEntityNotFound},
	} {
		if err := r.Report(ctx, alice.ID, tc.in); !errors.Is(err, tc.want) {
			t.Errorf("%s: err = %v, want %v", name, err, tc.want)
		}
	}
	if n := len(f.reportsOn(bob.EntityID)); n != 0 {
		t.Fatalf("invalid reports stored %d rows", n)
	}

	// Exactly at the limit is fine, counted in characters, not bytes.
	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonOther, Details: strings.Repeat("é", MaxReportDetails)}); err != nil {
		t.Fatalf("details at the limit: %v", err)
	}
}

func TestReportOncePerOpenReportAndOptionalBlock(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
	r := f.reports()

	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonFakeProfile, Details: " stolen photos "}); err != nil {
		t.Fatal(err)
	}
	if blocked, _ := f.blocks().BlockedByUser(ctx, alice.ID, bob.EntityID); blocked {
		t.Fatal("reporting without also_block blocked")
	}
	// Again while the first is open: refused as already reported, nothing new
	// stored, but the block asked for this time is applied.
	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonScam, AlsoBlock: true}); !errors.Is(err, ErrAlreadyReported) {
		t.Fatalf("second report: err = %v, want ErrAlreadyReported", err)
	}
	got := f.reportsOn(bob.EntityID)
	if len(got) != 1 || got[0].Reason != entities.ReportReasonFakeProfile || got[0].Details != "stolen photos" || got[0].Status != entities.ReportStatusOpen {
		t.Fatalf("reports on bob = %+v; want the first one only, trimmed and open", got)
	}
	if blocked, _ := f.blocks().BlockedByUser(ctx, alice.ID, bob.EntityID); !blocked {
		t.Fatal("also_block did not block")
	}
	// Someone else reporting the same person is a separate report.
	if err := r.Report(ctx, carol.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonHarassment}); err != nil {
		t.Fatal(err)
	}
	// Once the first is resolved, alice can report bob again.
	f.db.Exec("UPDATE user_reports SET status = 'dismissed' WHERE reporter_user_id = ?", alice.ID)
	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonHarassment}); err != nil {
		t.Fatal(err)
	}
	if n := len(f.reportsOn(bob.EntityID)); n != 3 {
		t.Fatalf("reports on bob = %d, want 3", n)
	}
}

func TestReportFromChatKeepsTheLastMessages(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, bob, zoe := f.user("alice"), f.user("bob"), f.user("zoe")
	for _, s := range [][2]*entities.User{{bob, alice}, {alice, bob}} {
		if _, err := f.swipe(s[0], s[0].EntityID, s[1].EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatal(err)
		}
	}
	chats := impl.NewChatRepository(f.db)
	conv, err := chats.GetConversationByEntityID(ctx, f.matchID(alice.EntityID, bob.EntityID))
	if err != nil {
		t.Fatal(err)
	}
	// 35 messages; the report keeps the last 30, oldest first.
	start := time.Now().Add(-time.Hour)
	for i := range 35 {
		m := &entities.Message{ConversationID: conv.ID, SenderID: bob.ID, Type: entities.MessageTypeText, Content: "msg " + string(rune('A'+i))}
		switch i {
		case 33:
			m.SenderID, m.Content = alice.ID, "stop it"
		case 34:
			m.Type, m.Content = entities.MessageTypeImage, "https://private.example/photo.jpg"
		}
		m.ID = uuid.New()
		m.CreatedAt = start.Add(time.Duration(i) * time.Minute)
		if err := chats.CreateMessage(ctx, m); err != nil {
			t.Fatal(err)
		}
	}
	r := f.reports()

	// Not your chat, or not about someone in it.
	if err := r.Report(ctx, zoe.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonHarassment, ConversationID: &conv.ID}); !errors.Is(err, ErrReportNotInChat) {
		t.Fatalf("zoe reporting from a chat she is not in: %v", err)
	}
	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: zoe.EntityID, Reason: entities.ReportReasonHarassment, ConversationID: &conv.ID}); !errors.Is(err, ErrReportNotInChat) {
		t.Fatalf("alice reporting zoe from her chat with bob: %v", err)
	}

	if err := r.Report(ctx, alice.ID, ReportInput{EntityID: bob.EntityID, Reason: entities.ReportReasonHarassment, ConversationID: &conv.ID}); err != nil {
		t.Fatal(err)
	}
	got := f.reportsOn(bob.EntityID)
	if len(got) != 1 || got[0].ConversationID == nil || *got[0].ConversationID != conv.ID {
		t.Fatalf("report = %+v", got)
	}
	ev := got[0].Evidence
	if len(ev) != 30 {
		t.Fatalf("evidence has %d messages, want 30", len(ev))
	}
	if ev[0].Content != "msg F" || ev[28].Content != "stop it" || ev[28].SenderName != "alice" {
		t.Fatalf("evidence order/content off: first %+v, 29th %+v", ev[0], ev[28])
	}
	if last := ev[29]; last.Type != "image" || last.Content != "" || last.SenderName != "bob" {
		t.Fatalf("an image must be kept by type only, without its URL: %+v", last)
	}

	// The evidence outlives the chat (unmatching deletes the messages).
	f.db.Exec("DELETE FROM messages WHERE conversation_id = ?", conv.ID)
	if ev := f.reportsOn(bob.EntityID)[0].Evidence; len(ev) != 30 {
		t.Fatalf("evidence after the chat was deleted: %d messages", len(ev))
	}
}
