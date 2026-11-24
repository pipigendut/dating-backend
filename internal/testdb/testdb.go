// Package testdb gives integration tests a real PostgreSQL database with the
// project's migrations applied.
//
// Tests that call Open are skipped unless TEST_DATABASE_URL is set, for example:
//
//	TEST_DATABASE_URL=postgres://postgres:password@localhost:5432/dating_test?sslmode=disable
//
// The database is wiped and rebuilt on first use, so as a safety net its name
// must end in "_test".
//
// `go test ./...` runs packages in parallel, so each test binary works in its
// own schema (named after its package) and never sees another's data.
package testdb

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres" // postgres driver for migrate
	_ "github.com/golang-migrate/migrate/v4/source/file"       // file source for migrate
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const envVar = "TEST_DATABASE_URL"

var (
	once    sync.Once
	shared  *gorm.DB
	openErr error
)

// Open returns a connection to the test database, rebuilt from the migrations
// the first time it is called in a test binary. Tests share the database, so
// each should create its own rows (unique users) rather than assume it is empty.
func Open(t *testing.T) *gorm.DB {
	t.Helper()

	dsn := os.Getenv(envVar)
	if dsn == "" {
		t.Skipf("%s is not set; skipping database integration test", envVar)
	}

	once.Do(func() { shared, openErr = prepare(dsn) })
	if openErr != nil {
		t.Fatalf("test database: %v", openErr)
	}
	return shared
}

func prepare(dsn string) (*gorm.DB, error) {
	u, err := url.Parse(dsn)
	if err != nil {
		return nil, fmt.Errorf("parse %s: %w", envVar, err)
	}
	if name := strings.TrimPrefix(u.Path, "/"); !strings.HasSuffix(name, "_test") {
		return nil, fmt.Errorf("refusing to wipe database %q: its name must end in \"_test\"", name)
	}

	root, err := repoRoot()
	if err != nil {
		return nil, err
	}
	schema, err := schemaName(root)
	if err != nil {
		return nil, err
	}

	// Start from an empty schema of our own.
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}
	if err := admin.Exec(fmt.Sprintf(`DROP SCHEMA IF EXISTS %q CASCADE; CREATE SCHEMA %q;`, schema, schema)).Error; err != nil {
		return nil, fmt.Errorf("reset schema: %w", err)
	}
	if sqlDB, err := admin.DB(); err == nil {
		_ = sqlDB.Close()
	}

	// Every connection, the migrator's included, resolves tables in that schema.
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	dsn = u.String()

	db, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return nil, fmt.Errorf("connect: %w", err)
	}

	m, err := migrate.New("file://"+filepath.ToSlash(filepath.Join(root, "migrations")), dsn)
	if err != nil {
		return nil, fmt.Errorf("load migrations: %w", err)
	}
	defer func() { _, _ = m.Close() }()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return nil, fmt.Errorf("apply migrations: %w", err)
	}

	return db, nil
}

// repoRoot walks up from the working directory to the folder holding go.mod.
func repoRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", errors.New("go.mod not found above the working directory")
		}
		dir = parent
	}
}

// schemaName derives a schema from the package under test, e.g.
// internal/services/admin -> test_internal_services_admin.
func schemaName(root string) (string, error) {
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, wd)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	b.WriteString("test_")
	for _, r := range strings.ToLower(rel) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteRune('_')
		}
	}
	name := b.String()
	if len(name) > 63 { // PostgreSQL identifier limit
		name = name[:63]
	}
	return name, nil
}
