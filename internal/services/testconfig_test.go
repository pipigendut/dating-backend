package services

import (
	"encoding/json"

	"github.com/pipigendut/dating-backend/internal/infra/seeds"
)

// testConfig is the ConfigService of tests: the seeded production values,
// with overrides. Values are JSON, as stored.
type testConfig struct {
	ConfigService
	values map[string]string
}

func newTestConfig(overrides map[string]string) *testConfig {
	c := &testConfig{values: map[string]string{}}
	for _, cfg := range seeds.AppConfigs(false) {
		c.values[cfg.Key] = cfg.Value
	}
	for k, v := range overrides {
		c.values[k] = v
	}
	return c
}

func (c *testConfig) Raw(key string) string { return c.values[key] }

func (c *testConfig) decode(key string, v any) { _ = json.Unmarshal([]byte(c.values[key]), v) }

func (c *testConfig) String(key string) (v string) { c.decode(key, &v); return }
func (c *testConfig) Int(key string) (v int)       { c.decode(key, &v); return }
func (c *testConfig) Float(key string) (v float64) { c.decode(key, &v); return }
func (c *testConfig) Bool(key string) (v bool)     { c.decode(key, &v); return }

func (c *testConfig) Missing(keys []string) []string {
	var missing []string
	for _, k := range keys {
		if _, ok := c.values[k]; !ok {
			missing = append(missing, k)
		}
	}
	return missing
}
