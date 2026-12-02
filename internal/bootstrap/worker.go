package bootstrap

import (
	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/background"
	"github.com/pipigendut/dating-backend/internal/background/jobs"
	"github.com/pipigendut/dating-backend/internal/background/workers"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/services"
)

// initWorkers initializes the Asynq client, server, and task handlers. The
// router it returns takes the handlers of services built after it (email).
func initWorkers(infra *Infrastructure, repos *Repositories) (*asynq.Client, *asynq.Server, *background.JobRouter) {
	if infra.Redis == nil {
		return nil, nil, nil
	}

	redisOpt := infra.RedisConfig.Asynq()

	asynqClient := asynq.NewClient(redisOpt)

	asynqServer := asynq.NewServer(
		redisOpt,
		asynq.Config{
			Logger:      logging.AsynqLogger(),
			Concurrency: 5,
			Queues: map[string]int{
				"default": 10,
			},
		},
	)

	// Setup Worker with Tracking Router
	notifyWorker := workers.NewNotificationWorker(repos.Chat, repos.User, repos.Redis, repos.Device, repos.Group, repos.Notification, infra.Push).WithLikes(repos.Swipe)
	cleanupHandler := jobs.NewUserCleanupHandler(infra.DB)

	jobRouter := background.NewJobRouter(repos.Job)
	jobRouter.RegisterHandler(services.TaskTypeNotificationGroup, notifyWorker.HandleNotificationGroupTask)
	jobRouter.RegisterHandler(services.TaskTypeNotificationMatch, notifyWorker.HandleMatchNotificationTask)
	jobRouter.RegisterHandler(services.TaskTypeNotificationLike, notifyWorker.HandleLikeNotificationTask)
	jobRouter.RegisterHandler(services.TaskTypeNotificationVerification, notifyWorker.HandleVerificationNotificationTask)
	jobRouter.RegisterHandler(services.TaskTypeNotificationReportReviewed, notifyWorker.HandleReportReviewedTask)
	jobRouter.RegisterHandler(services.TaskTypeNotificationEventInvite, notifyWorker.HandleEventInviteTask)
	jobRouter.RegisterHandler(services.TaskTypeNotificationNotice, notifyWorker.HandleNoticeTask)
	jobRouter.Mux().Handle(jobs.TaskUserCleanup, cleanupHandler)

	// Start Asynq Server in background
	go func() {
		if err := asynqServer.Run(jobRouter.Mux()); err != nil {
			logging.Fatal("asynq server failed", "error", err)
		}
	}()

	return asynqClient, asynqServer, jobRouter
}
