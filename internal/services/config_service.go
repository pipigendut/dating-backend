package services

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/repository"
)

var configLogger = logging.Component("config")

type ConfigService interface {
	LoadConfigs(ctx context.Context) error
	// String, Int, Float and Bool read a config stored as JSON; Raw returns
	// the JSON itself. There are no defaults: the seeder writes every config
	// and the server does not start while one is missing (Missing). A value
	// that is missing or of the wrong type logs an error and reads as zero.
	String(key string) string
	Int(key string) int
	Float(key string) float64
	Bool(key string) bool
	Raw(key string) string
	// Missing returns the keys that have no value.
	Missing(keys []string) []string
	Set(ctx context.Context, key, value string) error
	ResetDB(ctx context.Context) error
	GetAllCached(ctx context.Context) map[string]string
	// Changed announces a change to the other app instances (see Sync).
	Changed(ctx context.Context)
	// Sync keeps the configs current across app instances.
	Sync(ctx context.Context, bus ConfigBus, every time.Duration)
}

type configService struct {
	repo    repository.ConfigRepository
	configs map[string]string
	mu      sync.RWMutex
	bus     ConfigBus // nil without Sync
}

func NewConfigService(repo repository.ConfigRepository) ConfigService {
	srv := &configService{
		repo:    repo,
		configs: make(map[string]string),
	}

	// Initial load
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := srv.LoadConfigs(ctx); err != nil {
		configLogger.Warn("initial configs not loaded from the database", "error", err)
	}

	return srv
}

func (s *configService) LoadConfigs(ctx context.Context) error {
	configs, err := s.repo.GetAll(ctx)
	if err != nil {
		return err
	}

	// Replace the whole set, so keys removed from the database go too.
	fresh := make(map[string]string, len(configs))
	for _, cfg := range configs {
		fresh[cfg.Key] = cfg.Value
	}
	s.mu.Lock()
	s.configs = fresh
	s.mu.Unlock()
	return nil
}

func (s *configService) Raw(key string) string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.configs[key]
}

func (s *configService) String(key string) string {
	var v string
	s.decode(key, &v)
	return v
}

func (s *configService) Int(key string) int {
	var v int
	s.decode(key, &v)
	return v
}

func (s *configService) Float(key string) float64 {
	var v float64
	s.decode(key, &v)
	return v
}

func (s *configService) Bool(key string) bool {
	var v bool
	s.decode(key, &v)
	return v
}

func (s *configService) Missing(keys []string) []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var missing []string
	for _, k := range keys {
		if _, ok := s.configs[k]; !ok {
			missing = append(missing, k)
		}
	}
	return missing
}

// decode reads key into v, logging a config that is missing or not of v's type.
func (s *configService) decode(key string, v any) {
	raw := s.Raw(key)
	if raw == "" {
		configLogger.Error("config missing, run the seeder", "key", key)
		return
	}
	if err := json.Unmarshal([]byte(raw), v); err != nil {
		// Not the value: a config may hold anything (a page, a key).
		configLogger.Error("config has the wrong type", "key", key, "size", len(raw), "type", fmt.Sprintf("%T", v), "error", err)
	}
}

func (s *configService) Set(ctx context.Context, key, value string) error {
	if err := s.repo.Set(ctx, key, value); err != nil {
		return err
	}

	s.mu.Lock()
	s.configs[key] = value
	s.mu.Unlock()

	s.Changed(ctx)
	return nil
}

func (s *configService) ResetDB(ctx context.Context) error {
	return s.repo.DeleteAll(ctx)
}

func (s *configService) GetAllCached(ctx context.Context) map[string]string {
	s.mu.RLock()
	defer s.mu.RUnlock()

	result := make(map[string]string)
	for k, v := range s.configs {
		result[k] = v
	}
	return result
}
