package bootstrap

import (
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

// The access log never holds a query string: the web socket's access token
// and invite tokens travel there.
func TestAccessLogLeavesOutTheQuery(t *testing.T) {
	line := accessLog(gin.LogFormatterParams{
		TimeStamp: time.Now(), StatusCode: 101, Method: "GET", ClientIP: "10.0.0.1",
		Path: "/api/v1/ws?token=eyJhbGciOi.secret",
	})
	if strings.Contains(line, "token") || strings.Contains(line, "secret") || !strings.Contains(line, "/api/v1/ws") {
		t.Fatalf("log line %q", line)
	}
}
