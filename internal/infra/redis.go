package infra

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"strconv"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

// RedisConfig is how to reach Redis (or Valkey), for the app's client and
// for the background jobs (asynq).
type RedisConfig struct {
	Host string
	Port string
	// Username is for Redis ACL users; managed services name theirs
	// ("default"). Empty: the password alone.
	Username string
	Password string
	DB       int
	// TLS is required by managed Redis/Valkey (e.g. DigitalOcean's).
	TLS bool
}

// RedisConfigFromEnv reads REDIS_HOST, REDIS_PORT, REDIS_USERNAME,
// REDIS_PASSWORD, REDIS_DB (0 when unset) and REDIS_TLS (true/false).
func RedisConfigFromEnv() (RedisConfig, error) {
	c := RedisConfig{
		Host:     os.Getenv("REDIS_HOST"),
		Port:     os.Getenv("REDIS_PORT"),
		Username: os.Getenv("REDIS_USERNAME"),
		Password: os.Getenv("REDIS_PASSWORD"),
	}
	if v := os.Getenv("REDIS_DB"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			return c, fmt.Errorf("invalid REDIS_DB %q: must be a non-negative integer", v)
		}
		c.DB = n
	}
	if v := os.Getenv("REDIS_TLS"); v != "" {
		on, err := strconv.ParseBool(v)
		if err != nil {
			return c, fmt.Errorf("invalid REDIS_TLS %q: must be true or false", v)
		}
		c.TLS = on
	}
	return c, nil
}

func (c RedisConfig) addr() string { return net.JoinHostPort(c.Host, c.Port) }

func (c RedisConfig) tlsConfig() *tls.Config {
	if !c.TLS {
		return nil
	}
	return &tls.Config{ServerName: c.Host, MinVersion: tls.VersionTLS12}
}

// Asynq is the same connection for asynq's client and server.
func (c RedisConfig) Asynq() asynq.RedisClientOpt {
	return asynq.RedisClientOpt{Addr: c.addr(), Username: c.Username, Password: c.Password, DB: c.DB, TLSConfig: c.tlsConfig()}
}

// NewRedisClient connects and checks the connection.
func NewRedisClient(c RedisConfig) (*redis.Client, error) {
	rdb := redis.NewClient(&redis.Options{
		Addr:      c.addr(),
		Username:  c.Username,
		Password:  c.Password,
		DB:        c.DB,
		TLSConfig: c.tlsConfig(),
	})
	if err := rdb.Ping(context.Background()).Err(); err != nil {
		return nil, err
	}
	return rdb, nil
}
