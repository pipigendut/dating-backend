package background

import (
	"context"
	"encoding/json"

	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/repository"
)

var logger = logging.Component("jobs")

// Base payload that all our jobs must include to track the job ID.
type BaseJobPayload struct {
	JobID string `json:"job_id"`
}

type JobRouter struct {
	mux     *asynq.ServeMux
	jobRepo repository.JobRepository
}

func NewJobRouter(jobRepo repository.JobRepository) *JobRouter {
	mux := asynq.NewServeMux()
	router := &JobRouter{
		mux:     mux,
		jobRepo: jobRepo,
	}

	// Each task runs under the uuid of the work that queued it; then the DB
	// statuses are kept automatically.
	mux.Use(logging.TaskMiddleware, router.trackingMiddleware)

	return router
}

func (r *JobRouter) Mux() *asynq.ServeMux {
	return r.mux
}

// trackingMiddleware wraps every job execution to update the jobs table in PostgreSQL.
func (r *JobRouter) trackingMiddleware(h asynq.Handler) asynq.Handler {
	return asynq.HandlerFunc(func(ctx context.Context, t *asynq.Task) error {
		// 1. Extract internal JobID from payload
		var basePayload BaseJobPayload
		if err := json.Unmarshal(t.Payload(), &basePayload); err != nil {
			logger.WarnContext(ctx, "job payload unreadable", "task", t.Type())
			return h.ProcessTask(ctx, t) // Not tracked by DB
		}

		jobID, err := uuid.Parse(basePayload.JobID)
		if err != nil {
			return h.ProcessTask(ctx, t) // Not tracked by DB
		}

		// 2. Mark as processing and increment attempt
		if err := r.jobRepo.IncrementJobAttempt(context.Background(), jobID); err != nil {
			logger.ErrorContext(ctx, "job attempt not recorded", "job_id", jobID, "error", err)
		}
		r.updateJobStatus(jobID, entities.JobStatusProcessing, nil)

		// 3. Execute the actual handler module
		handlerErr := h.ProcessTask(ctx, t)

		// 4. Handle Result
		if handlerErr != nil {
			errMsg := handlerErr.Error()
			r.updateJobStatus(jobID, entities.JobStatusFailed, &errMsg)
			return handlerErr // Return error to Asynq so it retries
		}

		// 5. Success
		r.updateJobStatus(jobID, entities.JobStatusCompleted, nil)
		return nil
	})
}

// updateJobStatus records the job status; a tracking failure is logged and
// must not change the outcome of the job itself.
func (r *JobRouter) updateJobStatus(jobID uuid.UUID, status entities.JobStatus, errMsg *string) {
	if err := r.jobRepo.UpdateJobStatus(context.Background(), jobID, status, errMsg); err != nil {
		logger.Error("job status not recorded", "job_id", jobID, "status", status, "error", err)
	}
}

// RegisterHandler binds a task type to a specific handler function.
func (r *JobRouter) RegisterHandler(taskType string, handler asynq.HandlerFunc) {
	r.mux.HandleFunc(taskType, handler)
}
