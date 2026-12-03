package v1

import (
	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/providers/identity"
)

func registerAuthRoutes(v1 *gin.RouterGroup, h *Handlers, cfg RouterConfig) {
	// These routes are open to anyone, so they are limited per client address
	// to slow down password guessing, account enumeration and signup spam.
	// The limits are generous because many users can share one address.
	limit := cfg.RateLimiter
	// Looking up emails, password guessing and emailing codes also need a
	// Turnstile token, so a script cannot do them at all, from however many
	// addresses.
	human := cfg.Turnstile

	authGroup := v1.Group("/auth")
	{
		authGroup.POST("/check-email", limit.For("auth-check-email"), human, h.Auth.CheckEmail)
		authGroup.POST("/register", limit.For("auth-register"), h.Auth.Register)
		authGroup.POST("/login", limit.For("auth-login"), human, h.Auth.Login)
		// Emailed codes: proving the email of a sign-up, and resetting a password.
		authGroup.POST("/email-codes", limit.For("auth-email-code"), human, h.Auth.RequestEmailCode)
		authGroup.POST("/email-codes/verify", limit.For("auth-email-code-verify"), h.Auth.VerifyEmailCode)
		authGroup.POST("/password-reset", limit.For("auth-email-code-verify"), h.Auth.ResetPassword)
		// Google and Apple: sign in, or finish the sign-up a sign-in started.
		// An Apple sign-in carries a nonce from /apple/nonce.
		authGroup.POST("/apple/nonce", limit.For("auth-apple-nonce"), h.Auth.AppleNonce)
		for _, p := range identity.Providers {
			authGroup.POST("/"+string(p), limit.For("auth-provider"), h.Auth.ProviderSignIn(p))
			authGroup.POST("/"+string(p)+"/register", limit.For("auth-register"), h.Auth.ProviderRegister(p))
		}
		authGroup.POST("/refresh", limit.For("auth-refresh"), h.Auth.Refresh)

		// Logout requires auth
		authGroup.POST("/logout", cfg.AuthMiddleware, h.Auth.Logout)
		authGroup.POST("/logout-all", cfg.AuthMiddleware, h.Auth.LogoutAll)
	}
}
