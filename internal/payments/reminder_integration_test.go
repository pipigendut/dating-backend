package payments

import (
	"context"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/services"
)

type noticesSent struct {
	services.NotificationService
	notices []services.NoticePayload
}

func (n *noticesSent) TriggerNotice(_ context.Context, p services.NoticePayload) error {
	n.notices = append(n.notices, p)
	return nil
}

type mailsSent struct{ to []string }

func (m *mailsSent) Send(_ context.Context, to, _, template, _ string, _ any) error {
	m.to = append(m.to, to+":"+template)
	return nil
}

// A subscription that does not renew is reminded of its end once, a few
// days before; one that renews, or ends later, is not.
func TestSubscriptionEndingReminder(t *testing.T) {
	t.Setenv("WEB_APP_URL", "https://app.example.test")
	f := newFixture(t)
	ending, later, renewing := f.user("ending"), f.user("later"), f.user("renewing")
	for _, u := range []*entities.User{ending, later} {
		f.paidPass(u, "premium_30", 20000)
	}
	period := time.Now().Add(2 * day).Truncate(time.Second)
	f.storeEvent(fakeStoreEvent{ID: "r-1", Kind: "purchase", User: renewing.ID.String(), Platform: "android",
		Product: *f.products["premium_30"].GoogleProductID, Tx: "gpr-1", OriginalTx: "gpr-1", PeriodEnd: &period})
	f.endsIn(ending, 2*day)
	if err := f.db.Model(&entities.UserSubscription{}).Where("user_id IN ?", []any{ending.ID, renewing.ID}).
		Update("started_at", time.Now().Add(-10*day)).Error; err != nil {
		t.Fatal(err)
	}

	push, mail := &noticesSent{}, &mailsSent{}
	r := services.NewSubscriptionReminders(f.db, push, mail)
	// Only this test's users: other tests share the database.
	sent := func() []string {
		var out []string
		for _, n := range push.notices {
			for _, id := range n.UserIDs {
				for _, u := range []*entities.User{ending, later, renewing} {
					if id == u.ID {
						out = append(out, u.FullName)
					}
				}
			}
		}
		return out
	}
	if _, err := r.Send(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := sent(); len(got) != 1 || got[0] != "ending" {
		t.Fatalf("reminded %v, want only ending", got)
	}
	if n := push.notices[len(push.notices)-1]; n.Data["notification_type"] != "subscription_ending" || n.Title == "" {
		t.Fatalf("notice = %+v", n)
	}
	found := false
	for _, to := range mail.to {
		if to == *ending.Email+":subscription_ending" {
			found = true
		}
	}
	if !found {
		t.Fatalf("no reminder email to %s: %v", *ending.Email, mail.to)
	}

	// Once per end; extending it gives a new end to be reminded of later.
	if _, err := r.Send(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := sent(); len(got) != 1 {
		t.Fatalf("reminded again: %v", got)
	}
	f.paidPass(ending, "premium_30", 20000)
	if _, err := r.Send(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if got := sent(); len(got) != 1 {
		t.Fatalf("reminded after extending: %v", got)
	}
	if _, err := r.Send(context.Background(), time.Now().Add(31*day)); err != nil {
		t.Fatal(err)
	}
	if got := sent(); len(got) != 2 || got[1] != "ending" {
		t.Fatalf("near the new end: %v (later has ended, renewing renews)", got)
	}
}
