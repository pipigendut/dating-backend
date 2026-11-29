package bootstrap

import (
	"log"
	"os"
	"strings"

	"github.com/pipigendut/dating-backend/internal/providers/email"
	"github.com/pipigendut/dating-backend/internal/providers/email/brevo"
	"github.com/pipigendut/dating-backend/internal/providers/email/mailpit"
	"github.com/pipigendut/dating-backend/internal/providers/email/resend"
	"github.com/pipigendut/dating-backend/internal/providers/email/zeptomail"
)

// initEmailProviders registers the email providers whose credentials are set.
// Admins choose among them with the email_provider and
// email_fallback_provider app configs. Mailpit, which catches emails in a
// local inbox, is registered outside production only.
func initEmailProviders(appEnv string) *email.Registry {
	registry := email.NewRegistry()

	from := email.From{
		Address: strings.TrimSpace(os.Getenv("EMAIL_FROM_ADDRESS")),
		Name:    strings.TrimSpace(os.Getenv("EMAIL_FROM_NAME")),
	}
	if from.Address == "" {
		log.Printf("Warning: EMAIL_FROM_ADDRESS is empty: no email provider can send")
		return registry
	}
	if key := os.Getenv("RESEND_API_KEY"); key != "" {
		registry.Add(resend.New(resend.Config{APIKey: key, From: from}))
	}
	if key := os.Getenv("ZEPTOMAIL_API_KEY"); key != "" {
		registry.Add(zeptomail.New(zeptomail.Config{APIKey: key, From: from, BaseURL: os.Getenv("ZEPTOMAIL_BASE_URL")}))
	}
	if key := os.Getenv("BREVO_API_KEY"); key != "" {
		registry.Add(brevo.New(brevo.Config{APIKey: key, From: from}))
	}
	if url := strings.TrimSpace(os.Getenv("MAILPIT_URL")); url != "" && appEnv != "production" {
		registry.Add(mailpit.New(mailpit.Config{URL: url, From: from}))
	}
	log.Printf("Email providers configured: %v", registry.Configured())
	return registry
}
