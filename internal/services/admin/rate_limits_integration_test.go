package adminsvc

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/ratelimit"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// memoryConfigs is an in-memory configStore.
type memoryConfigs struct{ values map[string]string }

func (m *memoryConfigs) LoadConfigs(context.Context) error { return nil }
func (m *memoryConfigs) Set(_ context.Context, key, value string) error {
	m.values[key] = value
	return nil
}
func (m *memoryConfigs) ResetDB(context.Context) error                  { return nil }
func (m *memoryConfigs) GetAllCached(context.Context) map[string]string { return m.values }
func (m *memoryConfigs) Changed(context.Context)                        {}

func TestRateLimitConfig(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	actor := f.actorFor(f.admin(f.role(false, rbac.ConfigsManage)))

	store := &memoryConfigs{values: map[string]string{ratelimit.ConfigKey: "{}"}}
	catalog := ratelimit.NewCatalog()
	catalog.Declare("profile-update", "user", ratelimit.Limit{Max: 30, Window: time.Minute})
	catalog.UseOverrides(func() string { return store.values[ratelimit.ConfigKey] })
	svc := NewConfigService(store, nil, NewAuditor(impl.NewAuditRepository(f.db))).WithRateLimits(catalog)

	for _, bad := range []string{
		`{"profile-updte": {"max": 60}}`,
		`{"profile-update": {"max": 0}}`,
		`{"profile-update": {"window": "1m"}}`,
		`"60"`,
	} {
		if err := svc.Update(ctx, actor, ratelimit.ConfigKey, json.RawMessage(bad)); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: err = %v, want ErrValidation", bad, err)
		}
	}
	if store.values[ratelimit.ConfigKey] != "{}" {
		t.Fatalf("a refused value was stored: %s", store.values[ratelimit.ConfigKey])
	}

	if err := svc.Update(ctx, actor, ratelimit.ConfigKey, json.RawMessage(`{"profile-update": {"max": 60, "window_seconds": 120}}`)); err != nil {
		t.Fatal(err)
	}
	list := svc.RateLimits(ctx)
	if len(list) != 1 || !list[0].Overridden || list[0].Max != 60 || list[0].WindowSeconds != 120 || list[0].DefaultMax != 30 {
		t.Fatalf("rate limits = %+v", list)
	}
}
