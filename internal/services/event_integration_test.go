package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/weblinks"
)

// invitesSent records event notifications.
type invitesSent struct {
	mu      sync.Mutex
	calls   []EventInviteNotificationPayload
	notices []EventNoticePayload
}

func (n *invitesSent) TriggerEventInviteNotification(_ context.Context, p EventInviteNotificationPayload) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.calls = append(n.calls, p)
	return nil
}

func (n *invitesSent) TriggerEventNotice(_ context.Context, p EventNoticePayload) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.notices = append(n.notices, p)
	return nil
}

// noticesOf returns the notices of one type.
func (n *invitesSent) noticesOf(kind string) []EventNoticePayload {
	n.mu.Lock()
	defer n.mu.Unlock()
	var out []EventNoticePayload
	for _, p := range n.notices {
		if p.Data["notification_type"] == kind {
			out = append(out, p)
		}
	}
	return out
}

type eventFixture struct {
	*swipeFixture
	svc    *EventService
	repo   repository.EventRepository
	notify *invitesSent
}

func newEventFixture(t *testing.T) *eventFixture {
	f := newSwipeFixture(t)
	repo := impl.NewEventRepository(f.db)
	n := &invitesSent{}
	users := impl.NewUserRepo(f.db)
	reports := NewReportService(impl.NewReportRepository(f.db), impl.NewEntityRepository(f.db), f.blocks()).WithEvents(repo, users)
	return &eventFixture{swipeFixture: f, svc: NewEventService(repo, users, impl.NewBlockRepository(f.db), reports, n), repo: repo, notify: n}
}

// event creates an event in the given status, run by the given organizers.
func (f *eventFixture) event(status entities.EventStatus, quota, maxQuota int, organizers ...*entities.User) *entities.Event {
	f.t.Helper()
	ctx := context.Background()
	e := &entities.Event{
		Title: "Speed dating " + uuid.NewString()[:4], StartsAt: time.Now(), EndsAt: time.Now().Add(3 * time.Hour),
		Status: status, Quota: quota, MaxQuota: maxQuota, PrimaryColor: "#E11D48", SecondaryColor: "#FDF2F8",
		ParticipantKind: entities.EntityTypeUser, Settings: map[string]any{},
	}
	if err := f.repo.Create(ctx, e); err != nil {
		f.t.Fatal(err)
	}
	for _, o := range organizers {
		if err := f.repo.AddOrganizer(ctx, e.ID, o.ID, nil); err != nil {
			f.t.Fatal(err)
		}
	}
	return e
}

// join invites u directly and accepts.
func (f *eventFixture) join(org, u *entities.User, e *entities.Event) {
	f.t.Helper()
	ctx := context.Background()
	inv, err := f.svc.InviteByUsername(ctx, org.ID, e.ID, u.Username)
	if err != nil {
		f.t.Fatalf("invite %s: %v", u.FullName, err)
	}
	if _, err := f.svc.AcceptInvite(ctx, u.ID, inv.ID); err != nil {
		f.t.Fatalf("%s accepting: %v", u.FullName, err)
	}
}

func TestEventVisibilityAndRoles(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, alice, bob, stranger := f.user("org"), f.user("alice"), f.user("bob"), f.user("stranger")

	draft := f.event(entities.EventStatusDraft, 10, 20, org)
	if _, err := f.svc.Get(ctx, org.ID, draft.ID); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("a draft is visible in the app: %v", err)
	}

	e := f.event(entities.EventStatusPublished, 10, 20, org)
	f.join(org, alice, e)
	invite, err := f.svc.InviteByUsername(ctx, org.ID, e.ID, "@"+strings.ToUpper(bob.Username))
	if err != nil {
		t.Fatalf("inviting by username (with @, any case): %v", err)
	}

	for who, want := range map[*entities.User]EventRole{org: EventRoleOrganizer, alice: EventRoleParticipant, bob: EventRoleInvited} {
		v, err := f.svc.Get(ctx, who.ID, e.ID)
		if err != nil || v.Role != want {
			t.Errorf("%s: role %v, %v; want %s", who.FullName, v, err, want)
		}
	}
	if v, _ := f.svc.Get(ctx, bob.ID, e.ID); v.InviteID == nil || *v.InviteID != invite.ID {
		t.Error("an invitee does not get their invite id")
	}
	if _, err := f.svc.Get(ctx, stranger.ID, e.ID); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("a stranger sees the event: %v", err)
	}
	if _, err := f.svc.Participants(ctx, bob.ID, e.ID, repository.Page{}); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("an invitee sees the participants: %v", err)
	}

	mine := func(u *entities.User) repository.MyEvents {
		m, err := f.svc.MyEvents(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	if m := mine(org); len(m.Organizing) != 1 || m.Organizing[0].ID != e.ID || len(m.Participating)+len(m.Invitations) != 0 {
		t.Errorf("organizer's events = %+v", m)
	}
	if m := mine(alice); len(m.Participating) != 1 || len(m.Invitations)+len(m.Organizing) != 0 {
		t.Errorf("alice's events = %+v", m)
	}
	if m := mine(bob); len(m.Invitations) != 1 || m.Invitations[0].Event == nil || m.Invitations[0].Event.ID != e.ID {
		t.Errorf("bob's events = %+v", m)
	}
	// Organizers are not participants.
	list, err := f.svc.Participants(ctx, org.ID, e.ID, repository.Page{})
	if err != nil || list.Total != 1 || list.Rows[0].UserID == nil || *list.Rows[0].UserID != alice.ID {
		t.Fatalf("participants = %+v, %v; want only alice", list, err)
	}
}

func TestDirectInvites(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, org2, alice, bob := f.user("org"), f.user("org2"), f.user("alice"), f.user("bob")
	e := f.event(entities.EventStatusPublished, 10, 20, org, org2)

	inv, err := f.svc.InviteByUsername(ctx, org.ID, e.ID, alice.Username)
	if err != nil {
		t.Fatal(err)
	}
	if len(f.notify.calls) != 1 || f.notify.calls[0].UserID != alice.ID || f.notify.calls[0].InviteID != inv.ID {
		t.Fatalf("notifications = %+v", f.notify.calls)
	}
	for name, tc := range map[string]struct {
		by       *entities.User
		username string
		want     error
	}{
		"twice":               {org2, alice.Username, ErrAlreadyInvited},
		"an organizer":        {org, org2.Username, ErrOrganizerNotInvited},
		"an unknown username": {org, "nobody_here", ErrInviteeNotFound},
		"by a non-organizer":  {bob, alice.Username, ErrEventNotFound},
	} {
		if _, err := f.svc.InviteByUsername(ctx, tc.by.ID, e.ID, tc.username); !errors.Is(err, tc.want) {
			t.Errorf("inviting %s: %v, want %v", name, err, tc.want)
		}
	}

	// Only the invitee can accept, and only once.
	if _, err := f.svc.AcceptInvite(ctx, bob.ID, inv.ID); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("someone else accepted alice's invite: %v", err)
	}
	if _, err := f.svc.AcceptInvite(ctx, alice.ID, inv.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AcceptInvite(ctx, alice.ID, inv.ID); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("accepting twice: %v", err)
	}
	if _, err := f.svc.InviteByUsername(ctx, org.ID, e.ID, alice.Username); !errors.Is(err, ErrAlreadyParticipant) {
		t.Fatalf("inviting a participant: %v", err)
	}
	// A participant cannot run the event.
	if _, err := f.svc.InviteByUsername(ctx, alice.ID, e.ID, bob.Username); !errors.Is(err, ErrNotEventOrganizer) {
		t.Fatalf("a participant inviting: %v", err)
	}

	// Declining, and an expired invite.
	inv2, _ := f.svc.InviteByUsername(ctx, org.ID, e.ID, bob.Username)
	if err := f.svc.DeclineInvite(ctx, bob.ID, inv2.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AcceptInvite(ctx, bob.ID, inv2.ID); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("accepting a declined invite: %v", err)
	}
	inv3, err := f.svc.InviteByUsername(ctx, org.ID, e.ID, bob.Username)
	if err != nil {
		t.Fatalf("inviting again after a decline: %v", err)
	}
	f.db.Exec("UPDATE event_invites SET expires_at = now() - interval '1 minute' WHERE id = ?", inv3.ID)
	if _, err := f.svc.AcceptInvite(ctx, bob.ID, inv3.ID); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("accepting an expired invite: %v", err)
	}
}

func TestInviteLinksAreSingleUse(t *testing.T) {
	t.Setenv(weblinks.Env, "https://app.example.com")
	ctx := context.Background()
	f := newEventFixture(t)
	org, alice, bob := f.user("org"), f.user("alice"), f.user("bob")
	e := f.event(entities.EventStatusPublished, 10, 20, org)

	link, err := f.svc.CreateInviteLink(ctx, org.ID, e.ID)
	if err != nil {
		t.Fatal(err)
	}
	if link.URL != "https://app.example.com/event-invite/"+link.Token || len(link.Token) < 40 {
		t.Fatalf("link = %+v", link)
	}
	// Only the hash is stored.
	if n := f.count("SELECT count(*) FROM event_invites WHERE token_hash = ?", link.Token); n != 0 {
		t.Fatal("the raw token is stored")
	}
	if p, err := f.svc.PreviewLink(ctx, link.Token); err != nil || !p.Usable || p.Event.ID != e.ID {
		t.Fatalf("preview = %+v, %v", p, err)
	}

	if id, err := f.svc.AcceptLink(ctx, alice.ID, link.Token); err != nil || id != e.ID {
		t.Fatalf("alice using the link: %v, %v", id, err)
	}
	if _, err := f.svc.AcceptLink(ctx, bob.ID, link.Token); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("a used link worked again: %v", err)
	}
	if p, _ := f.svc.PreviewLink(ctx, link.Token); p.Usable {
		t.Fatal("a used link previews as usable")
	}
	if _, err := f.svc.AcceptLink(ctx, bob.ID, "not-a-token"); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("a made-up token: %v", err)
	}

	// A revoked link is dead.
	link2, _ := f.svc.CreateInviteLink(ctx, org.ID, e.ID)
	if err := f.svc.RevokeInvite(ctx, org.ID, e.ID, link2.Invite.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.AcceptLink(ctx, bob.ID, link2.Token); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("a revoked link worked: %v", err)
	}
	// Direct invites cannot be used as links and vice versa.
	direct, _ := f.svc.InviteByUsername(ctx, org.ID, e.ID, bob.Username)
	link3, _ := f.svc.CreateInviteLink(ctx, org.ID, e.ID)
	if _, err := f.svc.AcceptInvite(ctx, bob.ID, link3.Invite.ID); !errors.Is(err, ErrInviteUnusable) {
		t.Fatalf("a link accepted as a direct invite: %v", err)
	}
	if _, err := f.svc.AcceptInvite(ctx, bob.ID, direct.ID); err != nil {
		t.Fatal(err)
	}
}

// burstJoin has n people use n links at the same moment and returns how
// many joined and how many found the event full.
func (f *eventFixture) burstJoin(org *entities.User, e *entities.Event, n int) (tokens []string, people []*entities.User, errs []error) {
	f.t.Helper()
	ctx := context.Background()
	for i := range n {
		link, err := f.svc.CreateInviteLink(ctx, org.ID, e.ID)
		if err != nil {
			f.t.Fatal(err)
		}
		tokens = append(tokens, link.Token)
		people = append(people, f.user(fmt.Sprintf("p%d", i)))
	}
	var wg sync.WaitGroup
	gate := make(chan struct{})
	errs = make([]error, n)
	for i := range n {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			<-gate // all start together
			_, errs[i] = f.svc.AcceptLink(ctx, people[i].ID, tokens[i])
		}(i)
	}
	close(gate)
	wg.Wait()
	return tokens, people, errs
}

func TestEventQuotaHoldsUnderConcurrentJoins(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org := f.user("org")
	const n = 30

	// A race is a matter of timing, so try a few bursts.
	var e *entities.Event
	var tokens []string
	var people []*entities.User
	var errs []error
	for round := range 4 {
		e = f.event(entities.EventStatusPublished, 1, 3, org)
		tokens, people, errs = f.burstJoin(org, e, n)
		joined, full := 0, 0
		for _, err := range errs {
			switch {
			case err == nil:
				joined++
			case errors.Is(err, ErrEventFull):
				full++
			default:
				t.Fatalf("unexpected: %v", err)
			}
		}
		if joined != 1 || full != n-1 {
			t.Fatalf("round %d: joined %d, full %d; want 1 and %d", round, joined, full, n-1)
		}
	}
	// No room: no new invites either.
	if _, err := f.svc.CreateInviteLink(ctx, org.ID, e.ID); !errors.Is(err, ErrEventFull) {
		t.Fatalf("a link for a full event: %v", err)
	}

	// The organizer raises the quota, within the maximum.
	if err := f.svc.SetQuota(ctx, org.ID, e.ID, 4); !errors.Is(err, ErrInvalidQuota) {
		t.Fatalf("quota above the maximum: %v", err)
	}
	if err := f.svc.SetQuota(ctx, org.ID, e.ID, 0); !errors.Is(err, ErrInvalidQuota) {
		t.Fatalf("quota below the participants: %v", err)
	}
	if err := f.svc.SetQuota(ctx, org.ID, e.ID, 3); err != nil {
		t.Fatal(err)
	}
	// The unused links still work now there is room.
	for i, err := range errs {
		if errors.Is(err, ErrEventFull) {
			if _, err := f.svc.AcceptLink(ctx, people[i].ID, tokens[i]); err != nil {
				t.Fatalf("after raising the quota: %v", err)
			}
			break
		}
	}
	if n, _ := f.repo.CountParticipants(ctx, e.ID); n != 2 {
		t.Fatalf("participants = %d, want 2", n)
	}
}

func TestRemoveParticipantAndInviteAgain(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, alice := f.user("org"), f.user("alice")
	e := f.event(entities.EventStatusOngoing, 5, 5, org)
	f.join(org, alice, e)

	if err := f.svc.RemoveParticipant(ctx, alice.ID, e.ID, alice.EntityID); !errors.Is(err, ErrNotEventOrganizer) {
		t.Fatalf("a participant removing someone: %v", err)
	}
	if err := f.svc.RemoveParticipant(ctx, org.ID, e.ID, alice.EntityID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Get(ctx, alice.ID, e.ID); !errors.Is(err, ErrEventNotFound) {
		t.Fatalf("a removed participant still sees the event: %v", err)
	}
	if err := f.svc.RemoveParticipant(ctx, org.ID, e.ID, alice.EntityID); !errors.Is(err, ErrParticipantNotFound) {
		t.Fatalf("removing twice: %v", err)
	}
	f.join(org, alice, e) // can come back
	if v, err := f.svc.Get(ctx, alice.ID, e.ID); err != nil || v.Role != EventRoleParticipant {
		t.Fatalf("after rejoining: %+v, %v", v, err)
	}
}

func TestEventStatusFlow(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, alice, bob := f.user("org"), f.user("alice"), f.user("bob")
	e := f.event(entities.EventStatusPublished, 5, 5, org)
	f.join(org, alice, e)

	if err := f.svc.Start(ctx, alice.ID, e.ID); !errors.Is(err, ErrNotEventOrganizer) {
		t.Fatalf("a participant starting the event: %v", err)
	}
	if err := f.svc.End(ctx, org.ID, e.ID); !errors.Is(err, ErrEventStatus) {
		t.Fatalf("ending an event that has not started: %v", err)
	}
	if err := f.svc.Start(ctx, org.ID, e.ID); err != nil {
		t.Fatal(err)
	}
	if err := f.svc.Start(ctx, org.ID, e.ID); !errors.Is(err, ErrEventStatus) {
		t.Fatalf("starting twice: %v", err)
	}
	if err := f.svc.End(ctx, org.ID, e.ID); err != nil {
		t.Fatal(err)
	}
	got, _ := f.repo.Get(ctx, e.ID)
	if got.Status != entities.EventStatusEnded || got.StartedAt == nil || got.EndedAt == nil {
		t.Fatalf("after start and end: %+v", got)
	}
	// People can still join an ended event (it is read-only for them).
	f.join(org, bob, e)

	// A cancelled event takes nobody.
	cancelled := f.event(entities.EventStatusPublished, 5, 5, org)
	link, _ := f.svc.CreateInviteLink(ctx, org.ID, cancelled.ID)
	f.db.Exec("UPDATE events SET status = 'cancelled' WHERE id = ?", cancelled.ID)
	if _, err := f.svc.AcceptLink(ctx, bob.ID, link.Token); !errors.Is(err, ErrInviteUnusable) && !errors.Is(err, ErrEventNotJoinable) {
		t.Fatalf("joining a cancelled event: %v", err)
	}
}

func TestEventParticipantsHideBlockedPeople(t *testing.T) {
	ctx := context.Background()
	f := newEventFixture(t)
	org, alice, bob, carol := f.user("org"), f.user("alice"), f.user("bob"), f.user("carol")
	e := f.event(entities.EventStatusOngoing, 10, 10, org)
	for _, u := range []*entities.User{alice, bob, carol} {
		f.join(org, u, e)
	}
	if err := f.blocks().Block(ctx, alice.ID, bob.EntityID); err != nil {
		t.Fatal(err)
	}
	names := func(viewer *entities.User) map[string]bool {
		list, err := f.svc.Participants(ctx, viewer.ID, e.ID, repository.Page{})
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]bool{}
		for _, r := range list.Rows {
			out[r.Name] = true
		}
		return out
	}
	if n := names(alice); n["bob"] || !n["carol"] || n["alice"] {
		t.Errorf("alice sees %v; bob must be hidden, and she is not listed to herself", n)
	}
	if n := names(bob); n["alice"] || !n["carol"] {
		t.Errorf("bob sees %v; alice must be hidden", n)
	}
	if n := names(org); !n["alice"] || !n["bob"] || !n["carol"] {
		t.Errorf("the organizer sees %v; everyone must be listed", n)
	}
}

func TestOrganizerCannotDeleteAccountWhileEventRuns(t *testing.T) {
	f := newEventFixture(t)
	users := NewUserService(impl.NewUserRepo(f.db), impl.NewJobRepository(f.db), nil, nil, nil, f.repo)
	org := f.user("busy-organizer")
	e := f.event(entities.EventStatusOngoing, 10, 10, org)

	err := users.DeleteAccount(org.ID)
	if !errors.Is(err, ErrOrganizesOngoingEvent) || !strings.Contains(err.Error(), e.Title) {
		t.Fatalf("deleting while organizing a running event: err = %v, want ErrOrganizesOngoingEvent naming %q", err, e.Title)
	}
	var left int64
	f.db.Model(&entities.User{}).Where("id = ?", org.ID).Count(&left)
	if left != 1 {
		t.Fatal("the account was deleted anyway")
	}

	// Published, ended and cancelled events do not hold the account.
	for _, status := range []entities.EventStatus{entities.EventStatusPublished, entities.EventStatusEnded, entities.EventStatusCancelled} {
		f.event(status, 10, 10, org)
	}
	if ok, err := f.repo.SetStatus(context.Background(), e.ID, []entities.EventStatus{entities.EventStatusOngoing}, entities.EventStatusEnded, time.Now()); err != nil || !ok {
		t.Fatalf("ending: %v %v", ok, err)
	}
	if err := users.DeleteAccount(org.ID); err != nil {
		t.Fatalf("deleting after the event ended: %v", err)
	}
	f.db.Model(&entities.User{}).Where("id = ?", org.ID).Count(&left)
	if left != 0 {
		t.Fatal("the account was not deleted after the event ended")
	}

	// A participant (not an organizer) of a running event can always leave.
	org2, guest := f.user("organizer-2"), f.user("guest")
	running := f.event(entities.EventStatusOngoing, 10, 10, org2)
	f.join(org2, guest, running)
	if err := users.DeleteAccount(guest.ID); err != nil {
		t.Fatalf("a participant deleting their account: %v", err)
	}
}
