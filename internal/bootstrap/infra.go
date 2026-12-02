package bootstrap

import (
	"os"

	"github.com/joho/godotenv"
	"github.com/pipigendut/dating-backend/internal/infra"
	"github.com/pipigendut/dating-backend/internal/logging"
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
	Push   push.Sender
	AppEnv string
	// Development is APP_ENV development: verbose logs, quicker seed values.
	Development bool
	// CloseLogs closes the log files.
	CloseLogs func() error
	// RedisConfig also connects the background jobs (asynq).
	RedisConfig infra.RedisConfig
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
	// The logger first, so everything after it is written through it.
	closeLogs, err := logging.Setup(logging.ConfigFromEnv(infra.IsDevelopment()))
	if err != nil {
		logging.Fatal("logging setup failed", "error", err)
	}
	if errSpecific != nil && errBase != nil {
		logger.Warn("neither the env file nor .env found, using system environment variables", "file", envFile)
	}

	// 1. Setup Infrastructure
	dbCfg := infra.ConfigFromEnv()

	db, err := infra.NewPostgresDB(dbCfg)
	if err != nil {
		logging.Fatal("database connection failed", "error", err)
	}

	redisCfg, err := infra.RedisConfigFromEnv()
	if err != nil {
		logging.Fatal("refusing to start", "error", err)
	}
	redisClient, err := infra.NewRedisClient(redisCfg)
	if err != nil {
		logging.Fatal("redis connection failed", "error", err)
	}

	// 1.5 Setup object storages (see internal/providers/storage)
	storages, err := storage.LoadFromEnv(os.Getenv)
	if err != nil {
		logger.Warn("storage configuration invalid, media uploads disabled", "error", err)
		storages = storage.NewRegistry()
	} else if len(storages.Names()) == 0 {
		logger.Warn("no storage configured (S3_BUCKET, GCS_BUCKET or ORACLE_BUCKET), media uploads disabled")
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
			logger.Warn("fcm client not initialized", "error", err)
		} else {
			pushSender = fcmClient
		}
	}

	return &Infrastructure{
		DB:          db,
		Redis:       redisClient,
		Storages:    storages,
		FaceVerify:  faceVerify,
		Push:        pushSender,
		AppEnv:      appEnv,
		RedisConfig: redisCfg,
		Development: infra.IsDevelopment(),
		CloseLogs:   closeLogs,
	}
}
