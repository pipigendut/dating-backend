package infra

import (
	"testing"
)

func TestDatabaseURL(t *testing.T) {
	c := Config{DBHost: "db-pg.example.com", DBPort: "25060", DBUser: "doadmin", DBPassword: "p@ss/w:rd?#", DBName: "swipee", DBSSLMode: "require"}
	want := "postgres://doadmin:p%40ss%2Fw%3Ard%3F%23@db-pg.example.com:25060/swipee?sslmode=require"
	if got := c.URL(); got != want {
		t.Fatalf("URL = %s, want %s", got, want)
	}
	c.DBSSLMode = ""
	if got := c.URL(); got != "postgres://doadmin:p%40ss%2Fw%3Ard%3F%23@db-pg.example.com:25060/swipee" {
		t.Fatalf("URL without sslmode = %s", got)
	}
}

func TestRedisConfigFromEnv(t *testing.T) {
	t.Setenv("REDIS_HOST", "redis.example.com")
	t.Setenv("REDIS_PORT", "25061")
	t.Setenv("REDIS_USERNAME", "default")
	t.Setenv("REDIS_PASSWORD", "secret")
	t.Setenv("REDIS_DB", "2")
	t.Setenv("REDIS_TLS", "true")
	c, err := RedisConfigFromEnv()
	if err != nil {
		t.Fatal(err)
	}
	opt := c.Asynq()
	if opt.Addr != "redis.example.com:25061" || opt.Username != "default" || opt.Password != "secret" || opt.DB != 2 ||
		opt.TLSConfig == nil || opt.TLSConfig.ServerName != "redis.example.com" {
		t.Fatalf("asynq options = %+v", opt)
	}

	t.Setenv("REDIS_TLS", "false")
	if c, _ := RedisConfigFromEnv(); c.Asynq().TLSConfig != nil {
		t.Fatal("TLS without REDIS_TLS")
	}
	for key, bad := range map[string]string{"REDIS_DB": "-1", "REDIS_TLS": "yes please"} {
		t.Setenv(key, bad)
		if _, err := RedisConfigFromEnv(); err == nil {
			t.Errorf("%s=%q was accepted", key, bad)
		}
		t.Setenv("REDIS_DB", "0")
		t.Setenv("REDIS_TLS", "false")
	}
}

func TestIsDevelopment(t *testing.T) {
	for env, want := range map[string]bool{"development": true, "Dev": true, "local": true, "production": false, "staging": false, "": false} {
		t.Setenv("APP_ENV", env)
		if got := IsDevelopment(); got != want {
			t.Errorf("APP_ENV=%q: %v, want %v", env, got, want)
		}
	}
	t.Setenv("APP_ENV", "production")
	if ConfigFromEnv().Verbose {
		t.Fatal("production logs every query")
	}
}
