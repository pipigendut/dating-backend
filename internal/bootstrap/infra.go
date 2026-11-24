package bootstrap

import (
	"log"
	"os"
	"strconv"

	"github.com/joho/godotenv"
	"github.com/pipigendut/dating-backend/internal/infra"
	"github.com/pipigendut/dating-backend/internal/infra/fcm"
	"github.com/pipigendut/dating-backend/internal/infra/ml"
	infraStorage "github.com/pipigendut/dating-backend/internal/infra/storage"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// Infrastructure holds all core infrastructure dependencies
type Infrastructure struct {
	DB         *gorm.DB
	Redis      *redis.Client
	Storages   *infraStorage.Registry
	MLProvider ml.FaceVerificationProvider
	FCMClient  *fcm.Client
	AppEnv     string
	RedisHost  string
	RedisPort  string
	RedisPass  string
	RedisDB    int
}

// initInfra initializes all core infrastructure components
func initInfra() *Infrastructure {
	// 0. Load environment variables based on APP_ENV
	appEnv := os.Getenv("APP_ENV")
	if appEnv == "" {
		appEnv = "development"
	}
	// .env.<APP_ENV> takes precedence when it exists (the server uses
	// .env.production); .env then fills in whatever is still unset. Neither
	// overrides variables already present in the process environment.
	envFile := ".env." + appEnv
	errSpecific := godotenv.Load(envFile)
	errBase := godotenv.Load()
	if errSpecific != nil && errBase != nil {
		log.Printf("Warning: neither %s nor .env found, using system environment variables", envFile)
	}

	// 1. Setup Infrastructure
	dbCfg := infra.Config{
		DBHost:     os.Getenv("DB_HOST"),
		DBUser:     os.Getenv("DB_USER"),
		DBPassword: os.Getenv("DB_PASSWORD"),
		DBName:     os.Getenv("DB_NAME"),
		DBPort:     os.Getenv("DB_PORT"),
		DBSSLMode:  "disable",
	}

	db, err := infra.NewPostgresDB(dbCfg)
	if err != nil {
		log.Fatalf("Failed to connect to database: %v", err)
	}

	redisHost := os.Getenv("REDIS_HOST")
	redisPort := os.Getenv("REDIS_PORT")
	redisPass := os.Getenv("REDIS_PASSWORD")

	redisDB := 0
	if v := os.Getenv("REDIS_DB"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 0 {
			log.Fatalf("Invalid REDIS_DB %q: must be a non-negative integer", v)
		}
		redisDB = n
	}

	redisClient, err := infra.NewRedisClient(redisHost, redisPort, redisPass, redisDB)
	if err != nil {
		log.Fatalf("Failed to connect to Redis: %v", err)
	}

	// 1.5 Setup object storages (see internal/infra/storage)
	storages, err := infraStorage.LoadFromEnv(os.Getenv)
	if err != nil {
		log.Printf("Warning: storage configuration is invalid, media uploads are disabled: %v", err)
		storages = infraStorage.NewRegistry()
	} else if len(storages.Names()) == 0 {
		log.Printf("Warning: no STORAGES configured, media uploads are disabled")
	}

	mlProvider, err := ml.NewProvider()
	if err != nil {
		log.Printf("Warning: Face Verification Provider not initialized: %v", err)
	}

	// 1.10 Setup FCM Client
	var fcmClient *fcm.Client
	svcAccountPath := os.Getenv("FIREBASE_SERVICE_ACCOUNT_PATH")
	if svcAccountPath != "" {
		var err error
		fcmClient, err = fcm.NewClient(svcAccountPath)
		if err != nil {
			log.Printf("Warning: FCM Client not initialized: %v", err)
		}
	}

	return &Infrastructure{
		DB:         db,
		Redis:      redisClient,
		Storages:   storages,
		MLProvider: mlProvider,
		FCMClient:  fcmClient,
		AppEnv:     appEnv,
		RedisHost:  redisHost,
		RedisPort:  redisPort,
		RedisPass:  redisPass,
		RedisDB:    redisDB,
	}
}
