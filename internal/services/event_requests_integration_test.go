package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/weblinks"
)

// public makes e a public event.
func (f *eventFixture) public(e *entities.Event) *entities.Event {
	f.t.Helper()
	if err := f.db.Model(e).Update("visibility", entities.EventPublic).Error; err != nil {
		f.t.Fatal(err)
	}
	e.Visibility = entities.EventPublic
	return e
}

// requestIDs lists the event's pending request IDs, oldest first.
func (f *eventFixture) requestIDs(org *entities.User, e *entities.Event) []uuid.UUID {
	f.t.Helper()
	rows, _, err := f.svc.Requests(context.Background(), org.ID, e.ID, repository.JoinRequestFilter{})
	if err != nil {
		f.t.Fatal(err)
	}
	ids := make([]uuid.UUID, len(rows))
	for i := range rows {
		ids[i] = rows[i].ID
	}
	return ids
}

// Anyone sees public events taking requests and can ask to join them; a
// private event stays hidden from people with nothing to do with it.
func TestPublicEventsAndRequests(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, rina := f.user("org"), f.user("rina")
	pub := f.public(f.event(entities.EventStatusPublished, 10, 10, org))
	priv := f.event(entities.EventStatusPublished, 10, 10, org)
	f.public(f.event(entities.EventStatusEnded, 10, 10, org)) // over: not listed

	publicFor := func(u *entities.User) *EventPage {
		p, err := f.svc.ListEvents(ctx, u.ID, EventListQuery{Section: repository.EventSectionPublic, Page: repository.Page{Number: 1, Size: repository.MaxPageSize}})
		if err != nil {
			t.Fatal(err)
		}
		// The test database is shared: keep this test's events.
		rows := p.Rows[:0]
		for _, r := range p.Rows {
			if r.Event.ID == pub.ID || r.Event.ID == priv.ID {
				rows = append(rows, r)
			}
		}
		p.Rows = rows
		return p
	}
	list := publicFor(rina)
	if len(list.Rows) != 1 || list.Rows[0].Event.ID != pub.ID {
		t.Fatalf("public events listed: %+v, want only the published public one", list.Rows)
	}
	if v, err := f.svc.Get(ctx, rina.ID, pub.ID); err != nil || v.Role != EventRoleVisitor || v.Request != nil {
		t.Fatalf("a public event to a stranger: %+v, %v", v, err)
	}
	if _, err := f.svc.Get(ctx, rina.ID, priv.ID); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("a private event to a stranger: %v", err)
	}
	if _, err := f.svc.Participants(ctx, rina.ID, pub.ID, repository.Page{}); !errors.Is(err, ErrNotEventParticipant) {
		t.Fatalf("a visitor listing participants: %v", err)
	}
	if _, err := f.svc.RequestToJoin(ctx, rina.ID, priv.ID); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("asking to join a private event from the app: %v", err)
	}
	if _, err := f.svc.RequestToJoin(ctx, org.ID, pub.ID); !errors.Is(err, ErrOrganizerNotInvited) {
		t.Fatalf("an organizer asking to join: %v", err)
	}

	q, err := f.svc.RequestToJoin(ctx, rina.ID, pub.ID)
	if err != nil || q.Status != entities.EventRequestPending || q.Via != entities.EventRequestViaList {
		t.Fatalf("asking to join: %+v, %v", q, err)
	}
	if _, err := f.svc.RequestToJoin(ctx, rina.ID, pub.ID); !errors.Is(err, ErrAlreadyRequested) {
		t.Fatalf("asking twice: %v", err)
	}
	if got := f.notify.noticesOf("event_request"); len(got) != 1 || len(got[0].UserIDs) != 1 || got[0].UserIDs[0] != org.ID {
		t.Fatalf("organizers told of the request: %+v", got)
	}
	list = publicFor(rina)
	if st, ok := list.Requests[pub.ID]; !ok || st.Status != entities.EventRequestPending {
		t.Fatalf("the list shows the request as %+v", list.Requests)
	}
	if v, _ := f.svc.Get(ctx, org.ID, pub.ID); v.PendingRequests != 1 {
		t.Fatalf("organizers see %d pending requests, want 1", v.PendingRequests)
	}

	// Withdrawn, then asked again.
	if err := f.svc.CancelRequest(ctx, rina.ID, pub.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.CancelRequest(ctx, rina.ID, pub.ID); !errors.Is(err, ErrRequestNotFound) {
		t.Fatalf("cancelling twice: %v", err)
	}
	if v, _ := f.svc.Get(ctx, rina.ID, pub.ID); v.Request != nil {
		t.Fatalf("after cancelling: %+v", v.Request)
	}
	if _, err := f.svc.RequestToJoin(ctx, rina.ID, pub.ID); err != nil {
		t.Fatalf("asking again after cancelling: %v", err)
	}

	// Invited people accept instead; taking part, they are no longer listed.
	budi := f.user("budi")
	if _, err := f.svc.InviteByUsername(ctx, org.ID, pub.ID, budi.Username); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.RequestToJoin(ctx, budi.ID, pub.ID); !errors.Is(err, ErrInvitedToEvent) {
		t.Fatalf("an invitee asking to join: %v", err)
	}
	f.join(org, f.user("sari"), pub)
	if list := publicFor(budi); len(list.Rows) != 0 {
		t.Fatalf("an invited event is also listed as public: %+v", list.Rows)
	}
}

// The share link leads anyone, to a private event too, to a request; a new
// link kills the old one.
func TestShareLinkLeadsToRequests(t *testing.T) {
	t.Setenv(weblinks.Env, "https://app.example.com")
	ctx := context.Background()
	f := newEventFixture(t)
	org, rina, budi := f.user("org"), f.user("rina"), f.user("budi")
	e := f.event(entities.EventStatusPublished, 10, 10, org) // private

	url, err := f.svc.ShareLink(ctx, org.ID, e.ID)
	if err != nil || !strings.HasPrefix(url, "https://app.example.com/event-invite/") {
		t.Fatalf("share link = %q, %v", url, err)
	}
	if again, _ := f.svc.ShareLink(ctx, org.ID, e.ID); again != url {
		t.Fatalf("the share link changed by itself: %q then %q", url, again)
	}
	if _, err := f.svc.ShareLink(ctx, rina.ID, e.ID); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("a stranger getting the share link: %v", err)
	}
	token := strings.TrimPrefix(url, "https://app.example.com/event-invite/")

	v, err := f.svc.PreviewShareLink(ctx, rina.ID, token)
	if err != nil || v.Event.ID != e.ID || v.Role != EventRoleVisitor {
		t.Fatalf("previewing the link: %+v, %v", v, err)
	}
	q, err := f.svc.RequestByShareLink(ctx, rina.ID, token)
	if err != nil || q.Via != entities.EventRequestViaLink {
		t.Fatalf("asking through the link: %+v, %v", q, err)
	}
	if v, _ := f.svc.PreviewShareLink(ctx, rina.ID, token); v.Request == nil || v.Request.Status != entities.EventRequestPending {
		t.Fatalf("the link shows the request as %+v", v.Request)
	}

	newURL, err := f.svc.NewShareLink(ctx, org.ID, e.ID)
	if err != nil || newURL == url {
		t.Fatalf("a new link: %q, %v", newURL, err)
	}
	if _, err := f.svc.RequestByShareLink(ctx, budi.ID, token); !errors.Is(err, ErrShareLinkUnusable) {
		t.Fatalf("the replaced link still works: %v", err)
	}
	if _, err := f.svc.RequestByShareLink(ctx, budi.ID, strings.TrimPrefix(newURL, "https://app.example.com/event-invite/")); err != nil {
		t.Fatalf("the new link: %v", err)
	}
	if _, err := f.svc.PreviewShareLink(ctx, budi.ID, "made-up"); !errors.Is(err, ErrShareLinkUnusable) {
		t.Fatalf("a made-up token: %v", err)
	}
}

// Organizers find requests by name, @username, age and gender, approve them
// in bulk up to the quota, and reject them; a rejected person waits out the
// cooldown before asking again.
func TestDecidingRequests(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, outsider := f.user("org"), f.user("outsider")
	e := f.public(f.event(entities.EventStatusPublished, 2, 5, org))

	woman := entities.MasterGender{Code: "w-" + uuid.NewString()[:6], Name: "Woman"}
	if err := f.db.Create(&woman).Error; err != nil {
		t.Fatal(err)
	}
	people := map[string]*entities.User{}
	for i, name := range []string{"Ayu", "Bima", "Citra"} {
		u := f.user(name)
		age := 22 + i*5 // 22, 27, 32
		f.db.Model(u).Update("date_of_birth", time.Now().AddDate(-age, 0, -1))
		if name != "Bima" {
			f.db.Model(u).Update("gender_id", woman.ID)
		}
		people[name] = u
		if _, err := f.svc.RequestToJoin(ctx, u.ID, e.ID); err != nil {
			t.Fatal(err)
		}
	}

	find := func(filter repository.JoinRequestFilter) []string {
		rows, total, err := f.svc.Requests(ctx, org.ID, e.ID, filter)
		if err != nil {
			t.Fatal(err)
		}
		if int(total) != len(rows) {
			t.Fatalf("total %d for %d rows", total, len(rows))
		}
		var names []string
		for _, r := range rows {
			names = append(names, r.Name)
		}
		return names
	}
	if got := find(repository.JoinRequestFilter{}); strings.Join(got, ",") != "Ayu,Bima,Citra" {
		t.Fatalf("all requests, oldest first: %v", got)
	}
	if got := find(repository.JoinRequestFilter{Search: "@" + strings.ToUpper(people["Bima"].Username)}); len(got) != 1 || got[0] != "Bima" {
		t.Fatalf("by @username: %v", got)
	}
	if got := find(repository.JoinRequestFilter{Search: "cit"}); len(got) != 1 || got[0] != "Citra" {
		t.Fatalf("by name: %v", got)
	}
	if got := find(repository.JoinRequestFilter{Search: "%"}); len(got) != 0 {
		t.Fatalf("a %% matched as a wildcard: %v", got)
	}
	if got := find(repository.JoinRequestFilter{MinAge: 25, MaxAge: 30}); len(got) != 1 || got[0] != "Bima" {
		t.Fatalf("aged 25-30: %v", got)
	}
	if got := find(repository.JoinRequestFilter{GenderID: &woman.ID}); strings.Join(got, ",") != "Ayu,Citra" {
		t.Fatalf("women: %v", got)
	}
	if _, _, err := f.svc.Requests(ctx, outsider.ID, e.ID, repository.JoinRequestFilter{}); !errors.Is(err, ErrNotEventOrganizer) {
		t.Fatalf("a non-organizer listing requests: %v", err)
	}

	// Everyone approved at once: two places, the oldest two get in.
	out, err := f.svc.DecideRequests(ctx, org.ID, e.ID, f.requestIDs(org, e), true)
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Approved) != 2 || out.Full != 1 {
		t.Fatalf("bulk approve: %d approved, %d full; want 2 and 1", len(out.Approved), out.Full)
	}
	if n, _ := f.repo.CountParticipants(ctx, e.ID); n != 2 {
		t.Fatalf("participants = %d, want 2", n)
	}
	if v, _ := f.svc.Get(ctx, people["Ayu"].ID, e.ID); v.Role != EventRoleParticipant {
		t.Fatalf("Ayu after approval: %s", v.Role)
	}
	if got := f.notify.noticesOf("event_request_approved"); len(got) != 1 || len(got[0].UserIDs) != 2 {
		t.Fatalf("approved people told: %+v", got)
	}

	// Citra stays pending; rejected, she waits out the cooldown.
	pending := f.requestIDs(org, e)
	if len(pending) != 1 {
		t.Fatalf("pending after the quota: %v", pending)
	}
	if out, err := f.svc.DecideRequests(ctx, org.ID, e.ID, pending, false); err != nil || len(out.Rejected) != 1 {
		t.Fatalf("reject: %+v, %v", out, err)
	}
	var cooldown *RequestCooldownError
	_, err = f.svc.RequestToJoin(ctx, people["Citra"].ID, e.ID)
	if !errors.As(err, &cooldown) || cooldown.RetryAt.Sub(time.Now()) < 59*time.Minute || cooldown.RetryAt.Sub(time.Now()) > time.Hour {
		t.Fatalf("asking again at once: %v, want to wait about an hour", err)
	}
	if v, _ := f.svc.Get(ctx, people["Citra"].ID, e.ID); v.Request == nil || v.Request.Status != entities.EventRequestRejected || v.Request.RetryAt == nil {
		t.Fatalf("Citra sees her request as %+v", v.Request)
	}
	f.db.Exec("UPDATE event_join_requests SET decided_at = NOW() - INTERVAL '61 minutes' WHERE user_id = ?", people["Citra"].ID)
	if _, err := f.svc.RequestToJoin(ctx, people["Citra"].ID, e.ID); err != nil {
		t.Fatalf("asking again after the cooldown: %v", err)
	}
	if got := f.notify.noticesOf("event_request_rejected"); len(got) != 1 {
		t.Fatalf("rejected people told: %+v", got)
	}
}
