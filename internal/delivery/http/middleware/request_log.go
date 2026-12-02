package middleware

import (
	"fmt"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/logging"
)

// RequestIDHeader carries a request's uuid, both ways: a client may send a
// UUID of its own (to follow one action from the app to the server), and
// every response has it.
const RequestIDHeader = "X-Request-ID"

var accessLog = logging.Component("http")

// quietPaths are asked often and routinely (presence, polling): written at
// debug unless they fail.
var quietPaths = []string{"/api/v1/presence", "/api/v1/users/active-status", "/health"}

// RequestLog gives each request its uuid (the client's X-Request-ID when it
// is a UUID, else a new one), puts it in the request's context for every
// line written while handling it (and the tasks it queues), sends it back
// in X-Request-ID, and writes one line when the response is sent. A panic is
// written with its stack and answered with a 500.
func RequestLog() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		ctx := logging.Continue(c.Request.Context(), c.GetHeader(RequestIDHeader))
		c.Header(RequestIDHeader, logging.UUID(ctx))
		c.Request = c.Request.WithContext(ctx)

		defer func() {
			if rec := recover(); rec != nil {
				accessLog.ErrorContext(c.Request.Context(), "panic",
					"error", fmt.Sprint(rec), "method", c.Request.Method, "path", c.Request.URL.Path,
					"stack", string(debug.Stack()))
				c.AbortWithStatus(http.StatusInternalServerError)
			}
			writeAccess(c, start)
		}()
		c.Next()
	}
}

func writeAccess(c *gin.Context, start time.Time) {
	status := c.Writer.Status()
	path := c.Request.URL.Path
	level := slog.LevelInfo
	switch {
	case status >= 500:
		level = slog.LevelError
	case status >= 400 && status != http.StatusUnauthorized && status != http.StatusNotFound:
		level = slog.LevelWarn
	case isQuiet(path):
		level = slog.LevelDebug
	}
	ctx := c.Request.Context()
	attrs := []any{
		"method", c.Request.Method, "path", path, "status", status,
		"latency", time.Since(start), "ip", c.ClientIP(),
	}
	if errs := c.Errors.ByType(gin.ErrorTypeAny); len(errs) > 0 {
		attrs = append(attrs, "error", errs.String())
	}
	accessLog.Log(ctx, level, c.Request.Method+" "+path, attrs...)
}

func isQuiet(path string) bool {
	for _, p := range quietPaths {
		if strings.HasPrefix(path, p) {
			return true
		}
	}
	return false
}
