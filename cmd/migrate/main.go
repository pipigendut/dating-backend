package main

import (
	"flag"
	"fmt"

	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
	"github.com/joho/godotenv"
	"github.com/pipigendut/dating-backend/internal/infra"
	"github.com/pipigendut/dating-backend/internal/logging"
)

var logger = logging.Component("migrate")

func main() {
	// 0. Load environment variables
	if err := godotenv.Load(); err != nil {
		logger.Warn("no .env file found, using system environment variables")
	}

	// 1. Setup Database Connection String
	db := infra.ConfigFromEnv()
	if db.DBHost == "" || db.DBUser == "" || db.DBName == "" {
		logging.Fatal("database configuration missing in .env")
	}
	dsn := db.URL()

	// 2. Parse Commands
	flag.Parse()
	args := flag.Args()
	if len(args) == 0 {
		logging.Fatal("please specify a command: up, down (undo the last migration), step <n>, version, or force <version>")
	}

	command := args[0]

	// 3. Initialize Migrate
	m, err := migrate.New(
		"file://migrations",
		dsn,
	)
	if err != nil {
		logging.Fatal("migrate not initialized", "error", err)
	}

	// 4. Execute Commands
	switch command {
	case "up":
		if err := m.Up(); err != nil && err != migrate.ErrNoChange {
			logging.Fatal("migrate up failed", "error", err)
		}
		logger.Info("migrate up successful")
	case "down":
		// One step only: undo the last migration. Rolling back everything
		// drops every table, so there is no command for it; use "step -N"
		// to go back several versions deliberately.
		if err := m.Steps(-1); err != nil && err != migrate.ErrNoChange {
			logging.Fatal("migrate down failed", "error", err)
		}
		if version, dirty, err := m.Version(); err == nil {
			logger.Info("migrate down successful", "version", version, "dirty", dirty)
		} else {
			logger.Info("migrate down successful, no migrations applied")
		}
	case "force":
		if len(args) < 2 {
			logging.Fatal("force command requires a version number")
		}
		var version int
		if _, err := fmt.Sscanf(args[1], "%d", &version); err != nil {
			logging.Fatal("invalid version number", "error", err)
		}
		if err := m.Force(version); err != nil {
			logging.Fatal("migrate force failed", "error", err)
		}
		logger.Info("migrate force successful")
	case "step":
		if len(args) < 2 {
			logging.Fatal("step command requires a number (e.g., 1 or -1)")
		}
		var n int
		if _, err := fmt.Sscanf(args[1], "%d", &n); err != nil {
			logging.Fatal("invalid step number", "error", err)
		}
		if err := m.Steps(n); err != nil && err != migrate.ErrNoChange {
			logging.Fatal("migrate step failed", "error", err)
		}
		logger.Info("migrate step successful", "steps", n)
	case "version":
		version, dirty, err := m.Version()
		if err != nil {
			logging.Fatal("version not read", "error", err)
		}
		fmt.Printf("Version: %d, Dirty: %v\n", version, dirty)
	default:
		logging.Fatal("unknown command", "command", command)
	}
}
