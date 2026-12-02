package logging

import (
	"fmt"
	"log/slog"
	"os"
)

// AsynqLogger writes the job queue's own lines (asynq) through this
// logger, as component=queue.
func AsynqLogger() *asynqLog { return &asynqLog{log: Component("queue")} }

type asynqLog struct{ log *slog.Logger }

func (a *asynqLog) Debug(args ...any) { a.log.Debug(fmt.Sprint(args...)) }
func (a *asynqLog) Info(args ...any)  { a.log.Info(fmt.Sprint(args...)) }
func (a *asynqLog) Warn(args ...any)  { a.log.Warn(fmt.Sprint(args...)) }
func (a *asynqLog) Error(args ...any) { a.log.Error(fmt.Sprint(args...)) }
func (a *asynqLog) Fatal(args ...any) {
	a.log.Error(fmt.Sprint(args...))
	os.Exit(1)
}
