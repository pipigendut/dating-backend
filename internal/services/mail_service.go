package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/logging"
	"github.com/pipigendut/dating-backend/internal/mail"
	"github.com/pipigendut/dating-backend/internal/providers/email"
)

var mailLogger = logging.Component("mail")

// App configs that choose the email provider. Both name a provider whose
// credentials are configured on the server; admins switch them from the
// dashboard and the next email uses the new choice.
const (
	ConfigEmailProvider = "email_provider"
	// ConfigEmailFallbackProvider takes over when the provider fails, or
	// "none".
	ConfigEmailFallbackProvider = "email_fallback_provider"
	EmailFallbackNone           = "none"
)

// TaskTypeEmailSend is the queued delivery of one email.
const TaskTypeEmailSend = "email:send"

// ErrNoEmailProvider: neither the chosen provider nor its fallback is
// configured on this server.
var ErrNoEmailProvider = errors.New("no configured email provider is selected")

// MailService sends the app's emails. Send renders a template and queues
// it; the queue's worker delivers it through the provider the admin chose,
// trying the fallback provider when that one fails, and retries later when
// both fail for a reason that may pass.
type MailService struct {
	providers *email.Registry
	config    ConfigService
	queue     *asynq.Client // nil: deliver while the request waits
}

func NewMailService(providers *email.Registry, config ConfigService, queue *asynq.Client) *MailService {
	return &MailService{providers: providers, config: config, queue: queue}
}

// Configured lists the providers this server can send with.
func (s *MailService) Configured() []string { return s.providers.Configured() }

// Send renders template for to and queues it. category groups it in the
// providers' dashboards.
func (s *MailService) Send(ctx context.Context, to, toName, template, category string, data any) error {
	r, err := mail.Render(template, data)
	if err != nil {
		return err
	}
	m := email.Message{To: to, ToName: toName, Subject: r.Subject, HTML: r.HTML, Text: r.Text, Category: category}
	if s.queue == nil {
		_, _, err := s.deliver(ctx, m)
		return err
	}
	payload, err := json.Marshal(m)
	if err != nil {
		return err
	}
	// Codes expire in minutes: a few quick retries, then give up.
	task := logging.NewTask(ctx, TaskTypeEmailSend, payload, asynq.MaxRetry(5), asynq.Timeout(30*time.Second))
	_, err = s.queue.EnqueueContext(ctx, task)
	return err
}

// HandleSendTask delivers a queued email.
func (s *MailService) HandleSendTask(ctx context.Context, t *asynq.Task) error {
	var m email.Message
	if err := json.Unmarshal(t.Payload(), &m); err != nil {
		return fmt.Errorf("%v: %w", err, asynq.SkipRetry)
	}
	if _, _, err := s.deliver(ctx, m); err != nil {
		if email.IsPermanent(err) {
			return fmt.Errorf("%v: %w", err, asynq.SkipRetry)
		}
		return err
	}
	return nil
}

// SendTest sends the test email through provider ("" for the selected one)
// right away, for admins checking a provider's setup. It returns the
// provider used and its message ID.
func (s *MailService) SendTest(ctx context.Context, to, provider string) (string, string, error) {
	if provider == "" {
		chain := s.chain()
		if len(chain) == 0 {
			return "", "", ErrNoEmailProvider
		}
		provider = chain[0].Code()
	}
	sender, ok := s.providers.Get(provider)
	if !ok {
		return "", "", fmt.Errorf("%w: %s", ErrNoEmailProvider, provider)
	}
	r, err := mail.Render("test", map[string]string{"Provider": provider})
	if err != nil {
		return "", "", err
	}
	id, err := sender.Send(ctx, email.Message{To: to, Subject: r.Subject, HTML: r.HTML, Text: r.Text, Category: "test"})
	return provider, id, err
}

// deliver sends m through the selected provider, then the fallback. The
// error is permanent only when every provider refused permanently.
func (s *MailService) deliver(ctx context.Context, m email.Message) (string, string, error) {
	chain := s.chain()
	if len(chain) == 0 {
		return "", "", ErrNoEmailProvider
	}
	var errs []error
	allPermanent := true
	for _, sender := range chain {
		id, err := sender.Send(ctx, m)
		if err == nil {
			return sender.Code(), id, nil
		}
		mailLogger.WarnContext(ctx, "send failed", "provider", sender.Code(), "category", m.Category, "to", maskEmail(m.To), "error", err)
		errs = append(errs, err)
		allPermanent = allPermanent && email.IsPermanent(err)
	}
	err := errors.Join(errs...)
	if allPermanent {
		return "", "", email.Permanent(err)
	}
	// Not wrapped: one provider's permanent refusal inside must not make the
	// whole delivery look permanent, or it would never be retried.
	return "", "", errors.New(err.Error())
}

// chain is the selected provider, then the fallback, without the ones this
// server has no credentials for.
func (s *MailService) chain() []email.Sender {
	var chain []email.Sender
	seen := map[string]bool{}
	for _, key := range []string{ConfigEmailProvider, ConfigEmailFallbackProvider} {
		code := s.configString(key)
		if code == "" || code == EmailFallbackNone || seen[code] {
			continue
		}
		seen[code] = true
		if sender, ok := s.providers.Get(code); ok {
			chain = append(chain, sender)
		} else {
			mailLogger.Warn("provider has no credentials on this server", "key", key, "provider", code)
		}
	}
	return chain
}

func (s *MailService) configString(key string) string {
	if s.config == nil {
		return ""
	}
	return strings.TrimSpace(s.config.String(key))
}

// maskEmail keeps addresses out of the logs: a***@example.com.
func maskEmail(addr string) string {
	at := strings.LastIndex(addr, "@")
	if at < 1 {
		return "***"
	}
	return addr[:1] + "***" + addr[at:]
}
