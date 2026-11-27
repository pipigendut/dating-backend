package impl

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Presence against a real Redis (skipped unless TEST_REDIS_ADDR is set).
func TestRedisPresence(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR is not set")
	}
	ctx := context.Background()
	rdb := redis.NewClient(&redis.Options{Addr: addr, DB: 15})
	defer func() { _ = rdb.Close() }()
	r := NewRedisRepository(rdb)
	user, other := uuid.New(), uuid.New()

	online := func() bool {
		t.Helper()
		got, err := r.OnlineUsers(ctx, []uuid.UUID{user, other})
		if err != nil {
			t.Fatal(err)
		}
		if got[other] {
			t.Fatal("a user who never connected is online")
		}
		return got[user]
	}

	if first, err := r.PresenceConnect(ctx, user, "phone", time.Minute); err != nil || !first {
		t.Fatalf("first connection: first=%v err=%v", first, err)
	}
	if first, _ := r.PresenceConnect(ctx, user, "tablet", time.Minute); first {
		t.Fatal("second connection counted as coming online")
	}
	if last, _ := r.PresenceDisconnect(ctx, user, "phone"); last || !online() {
		t.Fatal("closing one of two connections took the user offline")
	}
	if last, _ := r.PresenceDisconnect(ctx, user, "tablet"); !last || online() {
		t.Fatal("closing the last connection left the user online")
	}

	// A connection whose pings stopped expires, and does not hold the user
	// online for the next one.
	if _, err := r.PresenceConnect(ctx, user, "dead", 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := r.PresenceRefresh(ctx, user, "dead", 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	if online() {
		t.Fatal("an expired connection kept the user online")
	}
	if first, _ := r.PresenceConnect(ctx, user, "fresh", time.Minute); !first {
		t.Fatal("connecting after an expired one did not count as coming online")
	}
	_, _ = r.PresenceDisconnect(ctx, user, "fresh")
}
