package services

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	wsmsg "github.com/pipigendut/dating-backend/internal/websocket/message"
)

// memPresence keeps connections in memory: user → connection → expiry.
type memPresence struct {
	mu    sync.Mutex
	conns map[uuid.UUID]map[string]time.Time
	now   func() time.Time
}

func newMemPresence(now func() time.Time) *memPresence {
	return &memPresence{conns: map[uuid.UUID]map[string]time.Time{}, now: now}
}

func (m *memPresence) live(userID uuid.UUID) int {
	n := 0
	for _, exp := range m.conns[userID] {
		if exp.After(m.now()) {
			n++
		}
	}
	return n
}

func (m *memPresence) PresenceConnect(_ context.Context, userID uuid.UUID, connID string, ttl time.Duration) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	first := m.live(userID) == 0
	if m.conns[userID] == nil {
		m.conns[userID] = map[string]time.Time{}
	}
	m.conns[userID][connID] = m.now().Add(ttl)
	return first, nil
}

func (m *memPresence) PresenceRefresh(_ context.Context, userID uuid.UUID, connID string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.conns[userID][connID] = m.now().Add(ttl)
	return nil
}

func (m *memPresence) PresenceDisconnect(_ context.Context, userID uuid.UUID, connID string) (bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.conns[userID], connID)
	return m.live(userID) == 0, nil
}

func (m *memPresence) OnlineUsers(_ context.Context, ids []uuid.UUID) (map[uuid.UUID]bool, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[uuid.UUID]bool{}
	for _, id := range ids {
		out[id] = m.live(id) > 0
	}
	return out, nil
}

// sentEvents records what would go out over the WebSocket.
type sentEvents struct {
	mu   sync.Mutex
	sent map[uuid.UUID][]wsmsg.PresencePayload
}

func (s *sentEvents) SendToUser(_ context.Context, userID uuid.UUID, event wsmsg.WSEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sent[userID] = append(s.sent[userID], event.Payload.(wsmsg.PresencePayload))
}

// take returns and forgets what a user was sent.
func (s *sentEvents) take(userID uuid.UUID) []wsmsg.PresencePayload {
	s.mu.Lock()
	defer s.mu.Unlock()
	got := s.sent[userID]
	delete(s.sent, userID)
	return got
}

type presenceFixture struct {
	*swipeFixture
	svc    PresenceService
	store  *memPresence
	events *sentEvents
	clock  time.Time
}

func newPresenceFixture(t *testing.T) *presenceFixture {
	f := &presenceFixture{swipeFixture: newSwipeFixture(t), clock: time.Now().Truncate(time.Second)}
	f.store = newMemPresence(func() time.Time { return f.clock })
	f.events = &sentEvents{sent: map[uuid.UUID][]wsmsg.PresencePayload{}}
	svc := NewPresenceService(impl.NewPresenceRepository(f.db), f.store, f.events).(*presenceService)
	svc.now = func() time.Time { return f.clock }
	f.svc = svc
	return f
}

// seen is what viewer sees of the other person in conv, if anything.
func (f *presenceFixture) seen(viewer *entities.User, conv uuid.UUID) (Presence, bool) {
	f.t.Helper()
	got, err := f.svc.ForConversations(context.Background(), viewer.ID, []uuid.UUID{conv})
	if err != nil {
		f.t.Fatal(err)
	}
	p, ok := got[conv]
	return p, ok
}

func (f *presenceFixture) showActive(u *entities.User, show bool) {
	f.t.Helper()
	if err := f.svc.SetShowActive(context.Background(), u.ID, show); err != nil {
		f.t.Fatal(err)
	}
}

func TestPresenceFollowsConnections(t *testing.T) {
	ctx := context.Background()
	f := newPresenceFixture(t)
	alice, bob, stranger := f.user("alice"), f.user("bob"), f.user("stranger")
	conv := f.chatWith(alice, bob, alice.EntityID, bob.EntityID).ID

	f.svc.Connected(ctx, alice.ID, "phone")
	if got := f.events.take(bob.ID); len(got) != 1 || !got[0].Online || got[0].UserID != alice.ID {
		t.Fatalf("bob was told %+v, want alice online", got)
	}
	if got := f.events.take(stranger.ID); len(got) != 0 {
		t.Fatalf("someone alice does not chat with was told %+v", got)
	}
	if p, ok := f.seen(bob, conv); !ok || !p.Online || p.UserID != alice.ID {
		t.Fatalf("bob sees %+v (shown %v), want alice online", p, ok)
	}

	// A second device changes nothing; closing one of two neither.
	f.svc.Connected(ctx, alice.ID, "tablet")
	f.svc.Disconnected(ctx, alice.ID, "phone")
	if got := f.events.take(bob.ID); len(got) != 0 {
		t.Fatalf("bob was told %+v while alice stayed online", got)
	}

	f.clock = f.clock.Add(5 * time.Minute)
	f.svc.Refreshed(ctx, alice.ID, "tablet") // pings keep a quiet connection online
	f.svc.Disconnected(ctx, alice.ID, "tablet")
	got := f.events.take(bob.ID)
	if len(got) != 1 || got[0].Online || got[0].LastActiveAt == nil || !got[0].LastActiveAt.Equal(f.clock) {
		t.Fatalf("bob was told %+v, want alice offline, last active now", got)
	}
	if p, ok := f.seen(bob, conv); !ok || p.Online || !p.LastActiveAt.Equal(f.clock) {
		t.Fatalf("bob sees %+v (shown %v), want alice offline, last active now", p, ok)
	}
}

// A connection that dies without closing drops off once its pings stop.
func TestPresenceExpiresWithoutPings(t *testing.T) {
	ctx := context.Background()
	f := newPresenceFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	conv := f.chatWith(alice, bob, alice.EntityID, bob.EntityID).ID

	f.svc.Connected(ctx, alice.ID, "phone")
	f.clock = f.clock.Add(presenceTTL + time.Second)
	if p, _ := f.seen(bob, conv); p.Online {
		t.Fatal("alice still online after her connection stopped answering pings")
	}
	// Her next connection counts as coming online again.
	f.events.take(bob.ID)
	f.svc.Connected(ctx, alice.ID, "phone-2")
	if got := f.events.take(bob.ID); len(got) != 1 || !got[0].Online {
		t.Fatalf("bob was told %+v, want alice online", got)
	}
}

func TestHidingActivityWorksBothWays(t *testing.T) {
	ctx := context.Background()
	f := newPresenceFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	conv := f.chatWith(alice, bob, alice.EntityID, bob.EntityID).ID
	f.svc.Connected(ctx, alice.ID, "phone")
	f.svc.Connected(ctx, bob.ID, "phone")
	f.events.take(alice.ID)
	f.events.take(bob.ID)

	f.showActive(alice, false)
	if got := f.events.take(bob.ID); len(got) != 1 || got[0].Online || got[0].LastActiveAt != nil {
		t.Fatalf("bob was told %+v, want alice hidden", got)
	}
	if _, ok := f.seen(bob, conv); ok {
		t.Fatal("bob still sees alice, who hides her activity")
	}
	if _, ok := f.seen(alice, conv); ok {
		t.Fatal("alice hides her activity but still sees bob's")
	}

	// While hidden she comes and goes unannounced, and hears nothing of bob.
	f.svc.Disconnected(ctx, alice.ID, "phone")
	f.svc.Disconnected(ctx, bob.ID, "phone")
	f.svc.Connected(ctx, bob.ID, "phone")
	if got := f.events.take(bob.ID); len(got) != 0 {
		t.Fatalf("bob was told %+v about hidden alice", got)
	}
	if got := f.events.take(alice.ID); len(got) != 0 {
		t.Fatalf("hidden alice was told %+v", got)
	}

	f.showActive(alice, true)
	if got := f.events.take(bob.ID); len(got) != 1 || got[0].Online || got[0].LastActiveAt == nil {
		t.Fatalf("bob was told %+v, want alice back, offline", got)
	}
	if p, ok := f.seen(alice, conv); !ok || !p.Online {
		t.Fatalf("alice sees %+v (shown %v), want bob online", p, ok)
	}
	if show, _ := f.svc.ShowActive(ctx, alice.ID); !show {
		t.Fatal("setting not saved")
	}
}

func TestBlockHidesActivity(t *testing.T) {
	ctx := context.Background()
	f := newPresenceFixture(t)
	alice, bob := f.user("alice"), f.user("bob")
	conv := f.chatWith(alice, bob, alice.EntityID, bob.EntityID).ID

	if err := f.blocks().Block(ctx, bob.ID, alice.EntityID); err != nil {
		t.Fatal(err)
	}
	f.svc.Connected(ctx, alice.ID, "phone")
	if got := f.events.take(bob.ID); len(got) != 0 {
		t.Fatalf("bob, who blocked alice, was told %+v", got)
	}
	if _, ok := f.seen(alice, conv); ok {
		t.Fatal("alice sees bob, who blocked her")
	}
	if _, ok := f.seen(bob, conv); ok {
		t.Fatal("bob sees alice, whom he blocked")
	}
}

// Group chats have no one person whose activity to show.
func TestGroupChatsShowNoActivity(t *testing.T) {
	ctx := context.Background()
	f := newPresenceFixture(t)
	alice, bob, dave := f.user("alice"), f.user("bob"), f.user("dave")
	g := f.group("bob & dave", bob, dave)
	conv := f.chatWith(alice, bob, alice.EntityID, g.EntityID).ID

	f.svc.Connected(ctx, bob.ID, "phone")
	if got := f.events.take(alice.ID); len(got) != 0 {
		t.Fatalf("alice was told %+v from a group chat", got)
	}
	if _, ok := f.seen(alice, conv); ok {
		t.Fatal("a group chat shows someone's activity")
	}
}
