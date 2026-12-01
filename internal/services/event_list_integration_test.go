package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/invitecode"
	"github.com/pipigendut/dating-backend/internal/repository"
)

// at moves an event to start in `in` (negative: started already) and gives it
// a title tag and city, so a test finds its own events in the shared database.
func (f *eventFixture) at(e *entities.Event, in time.Duration, tag, city string) *entities.Event {
	f.t.Helper()
	e.StartsAt = time.Now().Add(in)
	e.EndsAt = e.StartsAt.Add(2 * time.Hour)
	e.Title = tag + " " + e.Title
	e.City = city
	if err := f.db.Model(&entities.Event{}).Where("id = ?", e.ID).
		Updates(map[string]any{"starts_at": e.StartsAt, "ends_at": e.EndsAt, "title": e.Title, "city": city}).Error; err != nil {
		f.t.Fatal(err)
	}
	return e
}

func (f *eventFixture) list(u *entities.User, q EventListQuery) []uuid.UUID {
	f.t.Helper()
	page, err := f.svc.ListEvents(context.Background(), u.ID, q)
	if err != nil {
		f.t.Fatal(err)
	}
	ids := make([]uuid.UUID, len(page.Rows))
	for i, r := range page.Rows {
		ids[i] = r.Event.ID
	}
	return ids
}

func sameIDs(got []uuid.UUID, want ...*entities.Event) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i].ID {
			return false
		}
	}
	return true
}

// Events has sections, each event in one only, happening now first then the
// soonest; See all narrows them and pages through them.
func TestEventSections(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, rina := f.user("org"), f.user("rina")
	tag := "t" + uuid.NewString()[:6]
	q := func(section repository.EventSection) EventListQuery {
		return EventListQuery{Section: section, Q: tag, Page: repository.Page{Number: 1, Size: 50}}
	}

	// rina takes part in two (one running), organizes one, is invited to a
	// public one, and sees three more public ones.
	running := f.at(f.event(entities.EventStatusPublished, 10, 10, org), time.Hour, tag, "Jakarta")
	f.join(org, rina, running)
	if err := f.svc.Start(ctx, org.ID, running.ID); err != nil {
		t.Fatal(err)
	}
	later := f.at(f.event(entities.EventStatusPublished, 10, 10, org), 9*24*time.Hour, tag, "Bandung")
	f.join(org, rina, later)
	hers := f.at(f.event(entities.EventStatusPublished, 10, 10, rina), 24*time.Hour, tag, "Jakarta")
	invitedPub := f.at(f.public(f.event(entities.EventStatusPublished, 10, 10, org)), 2*24*time.Hour, tag, "Bali")
	if _, err := f.svc.InviteByUsername(ctx, org.ID, invitedPub.ID, rina.Username); err != nil {
		t.Fatal(err)
	}
	soon := f.at(f.public(f.event(entities.EventStatusPublished, 1, 1, org)), 5*24*time.Hour, tag, "Jakarta")
	f.join(org, f.user("full"), soon) // full
	far := f.at(f.public(f.event(entities.EventStatusPublished, 10, 10, org)), 28*24*time.Hour, tag, "Jakarta")
	now := f.at(f.public(f.event(entities.EventStatusPublished, 10, 10, org)), 2*time.Hour, tag, "Bandung")
	f.join(org, f.user("x"), now)
	if err := f.svc.Start(ctx, org.ID, now.ID); err != nil {
		t.Fatal(err)
	}
	ended := f.at(f.event(entities.EventStatusPublished, 10, 10, org), -3*time.Hour, tag, "Jakarta")
	f.join(org, rina, ended)
	if err := f.svc.Start(ctx, org.ID, ended.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.End(ctx, org.ID, ended.ID); err != nil {
		t.Fatal(err)
	}
	f.at(f.public(f.event(entities.EventStatusDraft, 10, 10, org)), time.Hour, tag, "Jakarta") // never listed

	t.Run("sections, each event once, in order", func(t *testing.T) {
		if got := f.list(rina, q(repository.EventSectionMine)); !sameIDs(got, running, hers, later) {
			t.Fatalf("mine = %v; want running, then tomorrow (hers), then in 9 days", got)
		}
		if got := f.list(rina, q(repository.EventSectionInvitations)); !sameIDs(got, invitedPub) {
			t.Fatalf("invitations = %v", got)
		}
		if got := f.list(rina, q(repository.EventSectionPublic)); !sameIDs(got, now, soon, far) {
			t.Fatalf("public = %v; want happening now, then in 5 days, then in 4 weeks (not the invited one)", got)
		}
		if got := f.list(rina, q(repository.EventSectionPast)); !sameIDs(got, ended) {
			t.Fatalf("past = %v", got)
		}
	})

	t.Run("cards", func(t *testing.T) {
		page, _ := f.svc.ListEvents(ctx, rina.ID, q(repository.EventSectionMine))
		for _, r := range page.Rows {
			if r.Organizer != (r.Event.ID == hers.ID) {
				t.Fatalf("organizer flag on %s = %v", r.Event.Title, r.Organizer)
			}
		}
		inv, _ := f.svc.ListEvents(ctx, rina.ID, q(repository.EventSectionInvitations))
		if inv.Rows[0].InviteID == nil {
			t.Fatal("an invitation has no invite id to accept")
		}
	})

	t.Run("filters", func(t *testing.T) {
		filter := q(repository.EventSectionPublic)
		filter.When = repository.EventWhenNow
		if got := f.list(rina, filter); !sameIDs(got, now) {
			t.Fatalf("happening now = %v", got)
		}
		filter.When = repository.EventWhenWeek
		if got := f.list(rina, filter); !sameIDs(got, now, soon) {
			t.Fatalf("this week = %v", got)
		}
		filter.When = repository.EventWhenAny
		filter.PlacesLeft = true
		if got := f.list(rina, filter); !sameIDs(got, now, far) {
			t.Fatalf("places left = %v (the full one is out)", got)
		}
		filter.PlacesLeft = false
		filter.City = "jakarta"
		if got := f.list(rina, filter); !sameIDs(got, soon, far) {
			t.Fatalf("in Jakarta = %v", got)
		}
		mine := q(repository.EventSectionMine)
		yes, no := true, false
		mine.Organizer = &yes
		if got := f.list(rina, mine); !sameIDs(got, hers) {
			t.Fatalf("organizing = %v", got)
		}
		mine.Organizer = &no
		if got := f.list(rina, mine); !sameIDs(got, running, later) {
			t.Fatalf("taking part = %v", got)
		}
		cities, err := f.svc.EventCities(ctx, rina.ID)
		if err != nil || !strings.Contains(strings.Join(cities, ","), "Bali") {
			t.Fatalf("cities = %v, %v", cities, err)
		}
	})

	t.Run("pages", func(t *testing.T) {
		filter := q(repository.EventSectionPublic)
		filter.Page = repository.Page{Number: 1, Size: 2}
		first, _ := f.svc.ListEvents(ctx, rina.ID, filter)
		filter.Page.Number = 2
		second, _ := f.svc.ListEvents(ctx, rina.ID, filter)
		if first.Total != 3 || len(first.Rows) != 2 || len(second.Rows) != 1 || second.Rows[0].Event.ID != far.ID {
			t.Fatalf("pages: %d of %d, then %d", len(first.Rows), first.Total, len(second.Rows))
		}
	})

	t.Run("accepting moves it to your events", func(t *testing.T) {
		inv, _ := f.svc.ListEvents(ctx, rina.ID, q(repository.EventSectionInvitations))
		if _, err := f.svc.AcceptInvite(ctx, rina.ID, *inv.Rows[0].InviteID); err != nil {
			t.Fatal(err)
		}
		if got := f.list(rina, q(repository.EventSectionInvitations)); len(got) != 0 {
			t.Fatalf("still an invitation: %v", got)
		}
		if got := f.list(rina, q(repository.EventSectionMine)); !sameIDs(got, running, hers, invitedPub, later) {
			t.Fatalf("mine after accepting = %v", got)
		}
	})
}

// An invite code leads anyone to a request to join, also for a private
// event; a new code kills the old one, and the share link is untouched.
func TestInviteCodeLeadsToRequests(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, rina, budi := f.user("org"), f.user("rina"), f.user("budi")
	e := f.event(entities.EventStatusPublished, 10, 10, org) // private

	code, err := f.svc.InviteCode(ctx, org.ID, e.ID)
	if err != nil || len(code) != invitecode.Length {
		t.Fatalf("invite code = %q, %v", code, err)
	}
	if again, _ := f.svc.InviteCode(ctx, org.ID, e.ID); again != code {
		t.Fatalf("the code changed by itself: %q then %q", code, again)
	}
	if _, err := f.svc.InviteCode(ctx, rina.ID, e.ID); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("a stranger getting the code: %v", err)
	}
	link, _ := f.svc.ShareLink(ctx, org.ID, e.ID)

	typed := strings.ToLower(invitecode.Format(code)) // as someone might type it
	v, err := f.svc.PreviewInviteCode(ctx, rina.ID, typed)
	if err != nil || v.Event.ID != e.ID || v.Role != EventRoleVisitor {
		t.Fatalf("previewing the code: %+v, %v", v, err)
	}
	q, err := f.svc.RequestByInviteCode(ctx, rina.ID, typed)
	if err != nil || q.Via != entities.EventRequestViaCode || q.Status != entities.EventRequestPending {
		t.Fatalf("asking with the code: %+v, %v", q, err)
	}
	if _, err := f.svc.RequestByInviteCode(ctx, rina.ID, code); !errors.Is(err, ErrAlreadyRequested) {
		t.Fatalf("asking twice: %v", err)
	}

	fresh, err := f.svc.NewInviteCode(ctx, org.ID, e.ID)
	if err != nil || fresh == code {
		t.Fatalf("a new code: %q, %v", fresh, err)
	}
	if _, err := f.svc.RequestByInviteCode(ctx, budi.ID, code); !errors.Is(err, ErrInviteCodeUnusable) {
		t.Fatalf("the replaced code still works: %v", err)
	}
	if _, err := f.svc.RequestByInviteCode(ctx, budi.ID, fresh); err != nil {
		t.Fatalf("the new code: %v", err)
	}
	if again, _ := f.svc.ShareLink(ctx, org.ID, e.ID); again != link {
		t.Fatal("a new code changed the share link")
	}
	for _, bad := range []string{"", "nope", "ABCD-EFG0"} {
		if _, err := f.svc.PreviewInviteCode(ctx, budi.ID, bad); !errors.Is(err, ErrInviteCodeUnusable) {
			t.Fatalf("code %q: %v", bad, err)
		}
	}
}
