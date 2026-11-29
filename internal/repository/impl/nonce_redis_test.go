package impl

import (
	"context"
	"os"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/redis/go-redis/v9"
)

// Sign-in nonces against a real Redis (skipped unless TEST_REDIS_ADDR is set).
func TestRedisSignInNonces(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR is not set")
	}
	ctx := context.Background()
	rdb := redis.NewClient(&redis.Options{Addr: addr, DB: 15})
	defer func() { _ = rdb.Close() }()
	store := NewNonceRepository(rdb)

	if ok, err := store.Consume(ctx, uuid.NewString()); err != nil || ok {
		t.Fatalf("a nonce never saved: ok=%v err=%v", ok, err)
	}

	// Of many requests with one nonce, exactly one gets it.
	nonce := uuid.NewString()
	if err := store.Save(ctx, nonce, time.Minute); err != nil {
		t.Fatal(err)
	}
	var won atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if ok, err := store.Consume(ctx, nonce); err == nil && ok {
				won.Add(1)
			}
		}()
	}
	wg.Wait()
	if won.Load() != 1 {
		t.Fatalf("%d requests used one nonce, want 1", won.Load())
	}

	expiring := uuid.NewString()
	if err := store.Save(ctx, expiring, 300*time.Millisecond); err != nil {
		t.Fatal(err)
	}
	time.Sleep(400 * time.Millisecond)
	if ok, _ := store.Consume(ctx, expiring); ok {
		t.Fatal("an expired nonce was accepted")
	}
}
