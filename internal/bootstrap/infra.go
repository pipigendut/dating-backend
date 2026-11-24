package bootstrap

import (
	"log"
	"os"
	"strconv"

	"github.com/joho/godotenv"
	"github.com/pipigendut/dating-backend/internal/infra"
	"github.com/pipigendut/dating-backend/internal/providers/faceverify"
	"github.com/pipigendut/dating-backend/internal/providers/push"
	"github.com/pipigendut/dating-backend/internal/providers/push/fcm"
	"github.com/pipigendut/dating-backend/internal/providers/storage"
	"github.com/redis/go-redis/v9"
	"gorm.io/gorm"
)

// Infrastructure holds all core infrastructure dependencies
type Infrastructure struct {
	DB       *gorm.DB
	Redis    *redis.Client
	Storages *storage.Registry
	// FaceVerify holds every face matching engine; face_verification_mode picks
	// one per request. ONNX is loaded on first use, never at startup.
	FaceVerify faceverify.Engines
	// Push is nil when FIREBASE_SERVICE_ACCOUNT_PATH is unset or FCM failed to start.
	Push      push.Sender
	AppEnv    string
	RedisHost string
	RedisPort string
	RedisPass string
	RedisDB   int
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

	// 1.5 Setup object storages (see internal/providers/storage)
	storages, err := storage.LoadFromEnv(os.Getenv)
	if err != nil {
		log.Printf("Warning: storage configuration is invalid, media uploads are disabled: %v", err)
		storages = storage.NewRegistry()
	} else if len(storages.Names()) == 0 {
		log.Printf("Warning: no STORAGES configured, media uploads are disabled")
	}

	// Face matching engines. Nothing is loaded here: the ONNX model is only
	// needed once face_verification_mode is auto_onnx and a selfie arrives.
	faceVerify := faceverify.NewEngines()

	// 1.10 Setup push notifications (FCM)
	// pushSender stays a nil interface unless the client starts, so callers can
	// check it against nil.
	var pushSender push.Sender
	if svcAccountPath := os.Getenv("FIREBASE_SERVICE_ACCOUNT_PATH"); svcAccountPath != "" {
		if fcmClient, err := fcm.NewClient(svcAccountPath); err != nil {
			log.Printf("Warning: FCM Client not initialized: %v", err)
		} else {
			pushSender = fcmClient
		}
	}

	return &Infrastructure{
		DB:         db,
		Redis:      redisClient,
		Storages:   storages,
		FaceVerify: faceVerify,
		Push:       pushSender,
		AppEnv:     appEnv,
		RedisHost:  redisHost,
		RedisPort:  redisPort,
		RedisPass:  redisPass,
		RedisDB:    redisDB,
	}
}
