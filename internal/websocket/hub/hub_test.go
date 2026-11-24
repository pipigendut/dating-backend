package hub

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/websocket/message"
)

// presenceRepo records online/offline transitions.
type presenceRepo struct {
	repository.RedisRepository
	mu      sync.Mutex
	online  map[uuid.UUID]int
	offline map[uuid.UUID]int
}

func newPresenceRepo() *presenceRepo {
	return &presenceRepo{online: map[uuid.UUID]int{}, offline: map[uuid.UUID]int{}}
}

func (r *presenceRepo) SetUserOnline(_ context.Context, id uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.online[id]++
	return nil
}

func (r *presenceRepo) SetUserOffline(_ context.Context, id uuid.UUID) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.offline[id]++
	return nil
}

func (r *presenceRepo) counts(id uuid.UUID) (online, offline int) {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.online[id], r.offline[id]
}

func startHub(t *testing.T) (*Hub, *presenceRepo) {
	t.Helper()
	repo := newPresenceRepo()
	h := NewHub(repo)
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go h.Run(ctx)
	return h, repo
}

// newConn builds a connection without a socket; events land in its send channel.
func newConn(h *Hub, userID uuid.UUID, buffer int) *Client {
	return &Client{hub: h, send: make(chan []byte, buffer), userID: userID}
}

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func received(c *Client) bool {
	select {
	case _, ok := <-c.send:
		return ok
	default:
		return false
	}
}

func isClosed(c *Client) bool {
	select {
	case _, ok := <-c.send:
		return !ok
	default:
		return false
	}
}

var ping = message.WSEvent{Type: message.EventReceiveMessage}

func TestEveryConnectionOfAUserReceivesEvents(t *testing.T) {
	h, _ := startHub(t)
	user := uuid.New()
	phone, tablet := newConn(h, user, 4), newConn(h, user, 4)

	h.register <- phone
	h.register <- tablet
	waitFor(t, "both connections", func() bool { return h.ConnectionCount(user) == 2 })

	h.BroadcastEvent(ping, user)
	if !received(phone) || !received(tablet) {
		t.Fatal("not every connection of the user received the event")
	}
}

// A client reconnects by opening a new socket while the old one is still
// closing. The old one's removal used to delete the new one from the hub,
// leaving the user connected but deaf.
func TestOldConnectionClosingDoesNotDropTheNewOne(t *testing.T) {
	h, repo := startHub(t)
	user := uuid.New()
	oldConn, newConn_ := newConn(h, user, 4), newConn(h, user, 4)

	h.register <- oldConn
	h.register <- newConn_
	h.unregister <- oldConn
	waitFor(t, "the old connection to be removed", func() bool { return h.ConnectionCount(user) == 1 })

	h.BroadcastEvent(ping, user)
	if !received(newConn_) {
		t.Fatal("the new connection stopped receiving events after the old one closed")
	}
	if !isClosed(oldConn) {
		t.Fatal("the old connection's channel was not closed")
	}
	if online, offline := repo.counts(user); online != 1 || offline != 0 {
		t.Fatalf("online=%d offline=%d, want the user online once and never offline", online, offline)
	}
}

func TestUserGoesOfflineOnlyWithTheirLastConnection(t *testing.T) {
	h, repo := startHub(t)
	user := uuid.New()
	a, b := newConn(h, user, 4), newConn(h, user, 4)

	h.register <- a
	h.register <- b
	h.unregister <- a
	waitFor(t, "one connection left", func() bool { return h.ConnectionCount(user) == 1 })
	if _, offline := repo.counts(user); offline != 0 {
		t.Fatal("user marked offline while still connected")
	}

	h.unregister <- b
	waitFor(t, "the user to go offline", func() bool { _, off := repo.counts(user); return off == 1 })
	if h.ConnectionCount(user) != 0 {
		t.Fatal("connections left after the last one closed")
	}
}

func TestUnregisteringTwiceIsHarmless(t *testing.T) {
	h, repo := startHub(t)
	user := uuid.New()
	conn := newConn(h, user, 4)

	h.register <- conn
	h.unregister <- conn
	h.unregister <- conn // would close the channel twice and panic the hub loop
	h.unregister <- conn

	// The hub loop is still alive and serving other users.
	other := uuid.New()
	h.register <- newConn(h, other, 4)
	waitFor(t, "the hub to keep running", func() bool { return h.ConnectionCount(other) == 1 })
	if _, offline := repo.counts(user); offline != 1 {
		t.Fatalf("offline recorded %d times, want once", offline)
	}
}

func TestDisconnectUserClosesAllTheirConnections(t *testing.T) {
	h, _ := startHub(t)
	user, bystander := uuid.New(), uuid.New()
	a, b, c := newConn(h, user, 4), newConn(h, user, 4), newConn(h, bystander, 4)

	h.register <- a
	h.register <- b
	h.register <- c
	waitFor(t, "connections", func() bool { return h.ConnectionCount(user) == 2 && h.ConnectionCount(bystander) == 1 })

	h.DisconnectUser(user)
	waitFor(t, "the user's connections to close", func() bool { return h.ConnectionCount(user) == 0 })
	if !isClosed(a) || !isClosed(b) {
		t.Fatal("not all of the user's connections were closed")
	}
	if h.ConnectionCount(bystander) != 1 {
		t.Fatal("another user's connection was affected")
	}
}

func TestStuckConnectionDoesNotBlockDelivery(t *testing.T) {
	h, _ := startHub(t)
	user := uuid.New()
	stuck, healthy := newConn(h, user, 1), newConn(h, user, 8)

	h.register <- stuck
	h.register <- healthy
	waitFor(t, "both connections", func() bool { return h.ConnectionCount(user) == 2 })

	done := make(chan struct{})
	go func() {
		for i := 0; i < 5; i++ { // more than the stuck connection can buffer
			h.BroadcastEvent(ping, user)
		}
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("broadcasting blocked on a connection that is not reading")
	}

	got := 0
	for received(healthy) {
		got++
	}
	if got != 5 {
		t.Fatalf("healthy connection received %d of 5 events", got)
	}
}

// Broadcasting while connections come and go must never send on a closed channel.
func TestBroadcastRacesWithDisconnects(t *testing.T) {
	h, _ := startHub(t)
	user := uuid.New()

	stop := make(chan struct{})
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				h.BroadcastEvent(ping, user)
			}
		}
	}()

	for i := 0; i < 300; i++ {
		conn := newConn(h, user, 2)
		h.register <- conn
		h.unregister <- conn
	}
	close(stop)
	wg.Wait()
}
