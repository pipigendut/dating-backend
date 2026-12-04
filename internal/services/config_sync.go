package services

import (
	"context"
	"time"

	"github.com/pipigendut/dating-backend/internal/logging"

	"github.com/redis/go-redis/v9"
)

// ConfigBus tells every app instance that the configs changed, so each
// reloads its in-memory copy. Without it, a change made in the dashboard only
// reached the instance that served the request.
type ConfigBus interface {
	// Publish announces a change.
	Publish(ctx context.Context) error
	// Subscribe delivers a notice for each change announced by any instance,
	// until ctx ends.
	Subscribe(ctx context.Context) <-chan struct{}
}

const configChangedChannel = "config:changed"

type redisConfigBus struct {
	rdb *redis.Client
}

// NewRedisConfigBus is a ConfigBus over Redis pub/sub.
func NewRedisConfigBus(rdb *redis.Client) ConfigBus {
	return &redisConfigBus{rdb: rdb}
}

func (b *redisConfigBus) Publish(ctx context.Context) error {
	return b.rdb.Publish(ctx, configChangedChannel, "1").Err()
}

func (b *redisConfigBus) Subscribe(ctx context.Context) <-chan struct{} {
	ps := b.rdb.Subscribe(ctx, configChangedChannel)
	out := make(chan struct{}, 1)
	go func() {
		defer close(out)
		defer func() { _ = ps.Close() }()
		msgs := ps.Channel() // reconnects by itself
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-msgs:
				if !ok {
					return
				}
				// Several changes in a row need one reload.
				select {
				case out <- struct{}{}:
				default:
				}
			}
		}
	}()
	return out
}

// Sync keeps this instance's configs current: it reloads them whenever any
// instance announces a change on bus, and every `every` in case a notice was
// missed (Redis pub/sub does not replay messages sent while disconnected).
// From then on, Set and Changed announce changes on bus.
func (s *configService) Sync(ctx context.Context, bus ConfigBus, every time.Duration) {
	s.mu.Lock()
	s.bus = bus
	s.mu.Unlock()

	notices := bus.Subscribe(ctx)
	ticker := time.NewTicker(every)
	go func() {
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case _, ok := <-notices:
				if !ok {
					return
				}
			case <-ticker.C:
			}
			reload := logging.Start(ctx) // each reload is its own piece of work
			if err := s.LoadConfigs(reload); err != nil {
				configLogger.ErrorContext(reload, "reload failed", "error", err)
			}
		}
	}()
}

// Changed announces that the configs changed (after a reset or a reload), so
// every instance reloads them.
func (s *configService) Changed(ctx context.Context) {
	s.mu.RLock()
	bus := s.bus
	s.mu.RUnlock()
	if bus == nil {
		return
	}
	if err := bus.Publish(ctx); err != nil {
		configLogger.ErrorContext(ctx, "change not announced to other instances", "error", err)
	}
}
