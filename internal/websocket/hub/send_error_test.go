package hub

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/services"
)

func TestSendErrorPayload(t *testing.T) {
	blocked := sendErrorPayload(fmt.Errorf("send: %w", services.ErrBlocked))
	if blocked.Code != http.StatusForbidden || blocked.Reason != "blocked" || blocked.Request != "SEND_MESSAGE" {
		t.Fatalf("blocked = %+v", blocked)
	}

	limited := sendErrorPayload(fmt.Errorf("send: %w", &services.TooManyMessagesError{RetryAfter: 12 * time.Second}))
	if limited.Code != http.StatusTooManyRequests || limited.Reason != "rate_limited" || limited.RetryAfter != 13 {
		t.Fatalf("limited = %+v, want 429 rate_limited retrying after 13s", limited)
	}

	internal := sendErrorPayload(errors.New("pq: connection refused at 10.0.0.5"))
	if internal.Code != http.StatusInternalServerError || internal.Reason != "" {
		t.Fatalf("internal = %+v", internal)
	}
	if internal.Message != "Message could not be sent" {
		t.Fatalf("an internal error leaked to the client: %q", internal.Message)
	}
}
