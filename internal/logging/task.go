package logging

import (
	"context"
	"time"

	"github.com/hibiken/asynq"
)

// taskUUIDHeader carries a queued task's uuid: the work that queued it.
const taskUUIDHeader = "uuid"

var queueLogger = Component("queue")

// NewTask is asynq.NewTask carrying ctx's uuid, so the task's lines keep
// the uuid of the request (or job) that queued it.
func NewTask(ctx context.Context, typename string, payload []byte, opts ...asynq.Option) *asynq.Task {
	headers := map[string]string{}
	if id := UUID(ctx); id != "" {
		headers[taskUUIDHeader] = id
	}
	return asynq.NewTaskWithHeaders(typename, payload, headers, opts...)
}

// TaskMiddleware runs each task under the uuid it was queued with (a new
// one if none), and writes when a task fails.
func TaskMiddleware(next asynq.Handler) asynq.Handler {
	return asynq.HandlerFunc(func(ctx context.Context, t *asynq.Task) error {
		ctx = Continue(ctx, t.Headers()[taskUUIDHeader])
		start := time.Now()
		err := next.ProcessTask(ctx, t)
		if err != nil {
			queueLogger.ErrorContext(ctx, "task failed", "task", t.Type(), "took", time.Since(start), "error", err)
		} else {
			queueLogger.DebugContext(ctx, "task done", "task", t.Type(), "took", time.Since(start))
		}
		return err
	})
}
