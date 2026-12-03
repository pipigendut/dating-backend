package middleware

import (
	"context"
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	base "github.com/pipigendut/dating-backend/internal/delivery/http/dto"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/providers/turnstile"
)

var turnstileLogger = logging.Component("turnstile")

// tokenVerifier is what RequireTurnstile needs of *turnstile.Verifier.
type tokenVerifier interface {
	Verify(ctx context.Context, token, remoteIP string) error
}

// RequireTurnstile lets a request through only with a good Cloudflare
// Turnstile token in the X-Turnstile-Token header. Each token works once. The
// refusals carry errors.code:
//   - 400 captcha_required: no token
//   - 403 captcha_failed: a wrong, expired or used token
//   - 503 captcha_unavailable: Cloudflare could not check it
//
// A nil verifier (Turnstile not configured) lets everything through.
func RequireTurnstile(v *turnstile.Verifier) gin.HandlerFunc {
	if v == nil {
		return func(*gin.Context) {}
	}
	return requireTurnstile(v)
}

func requireTurnstile(v tokenVerifier) gin.HandlerFunc {
	return func(c *gin.Context) {
		err := v.Verify(c.Request.Context(), c.GetHeader(turnstile.Header), c.ClientIP())
		switch {
		case err == nil:
			return
		case errors.Is(err, turnstile.ErrMissing):
			base.Error(c, http.StatusBadRequest, "Complete the security check first.", gin.H{"code": "captcha_required"})
		case errors.Is(err, turnstile.ErrRejected):
			base.Error(c, http.StatusForbidden, "The security check failed. Try again.", gin.H{"code": "captcha_failed"})
		default:
			turnstileLogger.ErrorContext(c.Request.Context(), "turnstile check failed", "path", c.FullPath(), "error", err)
			base.Error(c, http.StatusServiceUnavailable, "The security check is unavailable. Try again in a moment.", gin.H{"code": "captcha_unavailable"})
		}
		c.Abort()
	}
}
