package services

import (
	"context"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/redis/go-redis/v9"
)

// memConfigs is the configs table, shared by the "instances" of a test.
type memConfigs struct {
	mu   sync.Mutex
	rows map[string]string
}

func (m *memConfigs) GetAll(context.Context) ([]entities.AppConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]entities.AppConfig, 0, len(m.rows))
	for k, v := range m.rows {
		out = append(out, entities.AppConfig{Key: k, Value: v})
	}
	return out, nil
}
func (m *memConfigs) Get(_ context.Context, key string) (*entities.AppConfig, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return &entities.AppConfig{Key: key, Value: m.rows[key]}, nil
}
func (m *memConfigs) Set(_ context.Context, key, value string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows[key] = value
	return nil
}
func (m *memConfigs) DeleteAll(context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows = map[string]string{}
	return nil
}

// memBus delivers every published notice to every subscriber, like Redis.
type memBus struct {
	mu   sync.Mutex
	subs []chan struct{}
}

func (b *memBus) Publish(context.Context) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	for _, s := range b.subs {
		select {
		case s <- struct{}{}:
		default:
		}
	}
	return nil
}
func (b *memBus) Subscribe(context.Context) <-chan struct{} {
	b.mu.Lock()
	defer b.mu.Unlock()
	ch := make(chan struct{}, 1)
	b.subs = append(b.subs, ch)
	return ch
}

func eventually(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting until %s", what)
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestConfigChangesReachEveryInstance(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db := &memConfigs{rows: map[string]string{"max_limit_likes_free": "50", "old_key": "1"}}
	bus := &memBus{}
	a, b := NewConfigService(db), NewConfigService(db)
	a.Sync(ctx, bus, time.Hour)
	b.Sync(ctx, bus, time.Hour)

	// A change made on instance a (as from the dashboard) reaches b.
	if err := a.Set(ctx, "max_limit_likes_free", "80"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "b sees the new value", func() bool { return b.GetInt("max_limit_likes_free", 0) == 80 })

	// A reset on a removes keys on b too, not only changes them.
	_ = db.DeleteAll(ctx)
	_ = db.Set(ctx, "max_limit_likes_free", "50")
	_ = a.LoadConfigs(ctx)
	a.Changed(ctx)
	eventually(t, "b drops the removed key", func() bool {
		_, has := b.GetAllCached(ctx)["old_key"]
		return !has && b.GetInt("max_limit_likes_free", 0) == 50
	})
}

func TestConfigSyncReloadsPeriodicallyWhenANoticeIsMissed(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	db := &memConfigs{rows: map[string]string{"k": "1"}}
	c := NewConfigService(db)
	c.Sync(ctx, &memBus{}, 20*time.Millisecond)

	// Changed in the database with no notice at all.
	_ = db.Set(ctx, "k", "2")
	eventually(t, "the periodic reload picks it up", func() bool { return c.GetInt("k", 0) == 2 })
}

func TestConfigWithoutSyncStillWorksAlone(t *testing.T) {
	c := NewConfigService(&memConfigs{rows: map[string]string{"k": "1"}})
	if err := c.Set(context.Background(), "k", "3"); err != nil {
		t.Fatal(err)
	}
	c.Changed(context.Background()) // no bus: nothing to announce
	if c.GetInt("k", 0) != 3 {
		t.Fatal("a local change was lost")
	}
}

// The Redis bus, against a real Redis (skipped unless TEST_REDIS_ADDR is set).
func TestRedisConfigBus(t *testing.T) {
	addr := os.Getenv("TEST_REDIS_ADDR")
	if addr == "" {
		t.Skip("TEST_REDIS_ADDR is not set")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rdb := redis.NewClient(&redis.Options{Addr: addr})
	defer func() { _ = rdb.Close() }()

	db := &memConfigs{rows: map[string]string{"k": "1"}}
	a, b := NewConfigService(db), NewConfigService(db)
	a.Sync(ctx, NewRedisConfigBus(rdb), time.Hour)
	b.Sync(ctx, NewRedisConfigBus(rdb), time.Hour)
	time.Sleep(200 * time.Millisecond) // let the subscriptions start

	if err := a.Set(ctx, "k", "2"); err != nil {
		t.Fatal(err)
	}
	eventually(t, "b sees the change over Redis", func() bool { return b.GetInt("k", 0) == 2 })
}
