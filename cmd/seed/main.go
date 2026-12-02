package main

import (
	"github.com/joho/godotenv"
	"github.com/pipigendut/dating-backend/internal/infra"
	"github.com/pipigendut/dating-backend/internal/infra/seeds"
	"github.com/pipigendut/dating-backend/internal/logging"
)

var logger = logging.Component("seed")

func main() {
	// 0. Load environment variables
	if err := godotenv.Load(); err != nil {
		logger.Warn("no .env file found, using system environment variables")
	}

	// 1. Setup Infrastructure
	dbCfg := infra.ConfigFromEnv()

	db, err := infra.NewPostgresDB(dbCfg)
	if err != nil {
		logging.Fatal("database connection failed", "error", err)
	}

	// 2. Run Master Seeders
	logger.Info("seeding master data")
	if err := seeds.SeedMasterData(db); err != nil {
		logging.Fatal("master data seeders failed", "error", err)
	}

	logger.Info("seeding products and payment methods")
	if err := seeds.SeedPayments(db); err != nil {
		logging.Fatal("payments seed failed", "error", err)
	}

	logger.Info("seeding admin roles and the super admin")
	if err := seeds.SeedAdmins(db); err != nil {
		logging.Fatal("admins seed failed", "error", err)
	}
	logger.Info("seeding successful")
}
