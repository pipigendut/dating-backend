package seeds

import (
	"testing"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/testdb"
)

// seededConfigs seeds an empty app_configs table under APP_ENV and returns
// the values, inside a transaction that is rolled back (the test database is
// shared).
func seededConfigs(t *testing.T, appEnv string) map[string]string {
	t.Helper()
	t.Setenv("APP_ENV", appEnv)
	tx := testdb.Open(t).Begin()
	defer tx.Rollback()
	if err := tx.Exec("DELETE FROM app_configs").Error; err != nil {
		t.Fatal(err)
	}
	if err := SeedMasterData(tx); err != nil {
		t.Fatal(err)
	}
	var rows []entities.AppConfig
	if err := tx.Find(&rows).Error; err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	for _, r := range rows {
		out[r.Key] = r.Value
	}
	return out
}

func TestSeedConfigsPerEnvironment(t *testing.T) {
	production := map[string]string{
		"pass_recycle_minutes":           "4320",
		"like_expiry_hours":              "72",
		"swipe_impression_cooldown_free": "60",
		"incoming_like_delay_free":       "60",
		"max_free_swipes_per_day":        "10",
	}
	for _, env := range []string{"production", "staging", ""} {
		got := seededConfigs(t, env)
		for key, want := range production {
			if got[key] != want {
				t.Errorf("APP_ENV=%q: %s = %q, want the production %q", env, key, got[key], want)
			}
		}
	}

	dev := seededConfigs(t, "development")
	for key, want := range devConfigs {
		if dev[key] != want {
			t.Errorf("development: %s = %q, want %q", key, dev[key], want)
		}
	}
	if dev["max_free_swipes_per_day"] != "10" {
		t.Errorf("development changed a value it has no override for: %q", dev["max_free_swipes_per_day"])
	}
}
