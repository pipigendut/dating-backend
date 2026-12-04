package infra

import (
	"fmt"
	"net"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/pipigendut/dating-backend/internal/logging"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// Config is how to reach PostgreSQL.
type Config struct {
	DBHost     string
	DBUser     string
	DBPassword string
	DBName     string
	DBPort     string
	// DBSSLMode is libpq's sslmode (disable, require, verify-full...). Empty
	// leaves the driver's default, prefer: TLS when the server offers it.
	// Managed databases need require (or verify-full).
	DBSSLMode string
	// Verbose shows the values in the queries written (development); they
	// hold users' data. Which queries are written is LOG_LEVEL's (failed and
	// slow ones, every one at debug).
	Verbose bool
}

// ConfigFromEnv reads DB_HOST, DB_PORT, DB_USER, DB_PASSWORD, DB_NAME and
// DB_SSLMODE.
func ConfigFromEnv() Config {
	return Config{
		DBHost:     os.Getenv("DB_HOST"),
		DBUser:     os.Getenv("DB_USER"),
		DBPassword: os.Getenv("DB_PASSWORD"),
		DBName:     os.Getenv("DB_NAME"),
		DBPort:     os.Getenv("DB_PORT"),
		DBSSLMode:  os.Getenv("DB_SSLMODE"),
		Verbose:    IsDevelopment(),
	}
}

// IsDevelopment reports whether APP_ENV says development. Anything else,
// including no APP_ENV, runs as production.
func IsDevelopment() bool {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	return env == "development" || env == "dev" || env == "local"
}

// URL is the database as a postgres:// URL (for golang-migrate), with the
// user and password escaped.
func (c Config) URL() string {
	u := url.URL{
		Scheme: "postgres",
		User:   url.UserPassword(c.DBUser, c.DBPassword),
		Host:   net.JoinHostPort(c.DBHost, c.DBPort),
		Path:   "/" + c.DBName,
	}
	if c.DBSSLMode != "" {
		u.RawQuery = url.Values{"sslmode": {c.DBSSLMode}}.Encode()
	}
	return u.String()
}

func NewPostgresDB(cfg Config) (*gorm.DB, error) {
	dsn := fmt.Sprintf("host=%s user=%s password=%s dbname=%s port=%s",
		cfg.DBHost, cfg.DBUser, cfg.DBPassword, cfg.DBName, cfg.DBPort)
	if cfg.DBSSLMode != "" {
		dsn += " sslmode=" + cfg.DBSSLMode
	}

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{
		Logger: logging.GormLogger(cfg.Verbose),
	})
	if err != nil {
		return nil, err
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, err
	}

	// Connection Pool Settings
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(100)
	sqlDB.SetConnMaxLifetime(time.Hour)

	return db, nil
}
