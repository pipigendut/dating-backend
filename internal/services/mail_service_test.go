package services

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/pipigendut/dating-backend/internal/logging"

	"github.com/hibiken/asynq"
	"github.com/pipigendut/dating-backend/internal/providers/email"
)

// fakeSender records what it sent, or fails with err.
type fakeSender struct {
	code string
	err  error
	sent []email.Message
}

func (f *fakeSender) Code() string { return f.code }
func (f *fakeSender) Send(_ context.Context, m email.Message) (string, error) {
	if f.err != nil {
		return "", f.err
	}
	f.sent = append(f.sent, m)
	return f.code + "-id", nil
}

func mailWith(provider, fallback string, senders ...email.Sender) *MailService {
	cfg := newTestConfig(map[string]string{
		ConfigEmailProvider:         `"` + provider + `"`,
		ConfigEmailFallbackProvider: `"` + fallback + `"`,
	})
	return NewMailService(email.NewRegistry(senders...), cfg, nil)
}

func TestMailGoesThroughTheSelectedProvider(t *testing.T) {
	resend := &fakeSender{code: email.Resend}
	brevo := &fakeSender{code: email.Brevo}
	svc := mailWith(email.Brevo, EmailFallbackNone, resend, brevo)

	if err := svc.Send(context.Background(), "ana@example.com", "Ana", "test", "test", map[string]string{"Provider": "x"}); err != nil {
		t.Fatal(err)
	}
	if len(brevo.sent) != 1 || len(resend.sent) != 0 {
		t.Fatalf("brevo sent %d, resend %d", len(brevo.sent), len(resend.sent))
	}
	if m := brevo.sent[0]; m.To != "ana@example.com" || m.Subject == "" || !strings.Contains(m.HTML, "<html") || m.Text == "" {
		t.Fatalf("message = %+v", m)
	}
}

func TestMailFallback(t *testing.T) {
	ctx := context.Background()

	t.Run("the fallback sends when the provider fails", func(t *testing.T) {
		resend := &fakeSender{code: email.Resend, err: errors.New("503")}
		zepto := &fakeSender{code: email.ZeptoMail}
		code, _, err := mailWith(email.Resend, email.ZeptoMail, resend, zepto).deliver(ctx, email.Message{To: "a@b.co"})
		if err != nil || code != email.ZeptoMail || len(zepto.sent) != 1 {
			t.Fatalf("code %q, err %v, zepto sent %d", code, err, len(zepto.sent))
		}
	})

	t.Run("a provider without credentials is skipped", func(t *testing.T) {
		zepto := &fakeSender{code: email.ZeptoMail}
		code, _, err := mailWith(email.Resend, email.ZeptoMail, zepto).deliver(ctx, email.Message{To: "a@b.co"})
		if err != nil || code != email.ZeptoMail {
			t.Fatalf("code %q, err %v", code, err)
		}
	})

	t.Run("nothing usable selected", func(t *testing.T) {
		_, _, err := mailWith(email.Resend, EmailFallbackNone).deliver(ctx, email.Message{To: "a@b.co"})
		if !errors.Is(err, ErrNoEmailProvider) {
			t.Fatalf("err = %v", err)
		}
	})

	t.Run("permanent only when every provider refused for good", func(t *testing.T) {
		bad := &fakeSender{code: email.Resend, err: email.Permanent(errors.New("invalid address"))}
		down := &fakeSender{code: email.Brevo, err: errors.New("timeout")}
		_, _, err := mailWith(email.Resend, email.Brevo, bad, down).deliver(ctx, email.Message{To: "a@b.co"})
		if err == nil || email.IsPermanent(err) {
			t.Fatalf("one temporary failure: err = %v, permanent = %v", err, email.IsPermanent(err))
		}
		down.err = email.Permanent(errors.New("bad key"))
		_, _, err = mailWith(email.Resend, email.Brevo, bad, down).deliver(ctx, email.Message{To: "a@b.co"})
		if !email.IsPermanent(err) {
			t.Fatalf("all permanent: err = %v", err)
		}
	})
}

func TestQueuedMailIsNotRetriedWhenRetryingCannotHelp(t *testing.T) {
	bad := &fakeSender{code: email.Resend, err: email.Permanent(errors.New("invalid address"))}
	svc := mailWith(email.Resend, EmailFallbackNone, bad)
	payload, _ := json.Marshal(email.Message{To: "nobody"})
	if err := svc.HandleSendTask(context.Background(), asynq.NewTask(TaskTypeEmailSend, payload)); !errors.Is(err, asynq.SkipRetry) {
		t.Fatalf("err = %v, want SkipRetry", err)
	}
	bad.err = errors.New("503")
	if err := svc.HandleSendTask(context.Background(), asynq.NewTask(TaskTypeEmailSend, payload)); err == nil || errors.Is(err, asynq.SkipRetry) {
		t.Fatalf("a temporary failure: err = %v, want a retry", err)
	}
}

func TestSendTestUsesTheProviderAsked(t *testing.T) {
	resend := &fakeSender{code: email.Resend}
	brevo := &fakeSender{code: email.Brevo}
	svc := mailWith(email.Resend, EmailFallbackNone, resend, brevo)
	code, id, err := svc.SendTest(context.Background(), "admin@example.com", email.Brevo)
	if err != nil || code != email.Brevo || id != "brevo-id" || len(brevo.sent) != 1 || brevo.sent[0].Category != "test" {
		t.Fatalf("code %q id %q err %v", code, id, err)
	}
	if _, _, err := svc.SendTest(context.Background(), "admin@example.com", email.ZeptoMail); !errors.Is(err, ErrNoEmailProvider) {
		t.Fatalf("an unconfigured provider: err = %v", err)
	}
}

func TestMaskEmail(t *testing.T) {
	if got := logging.MaskEmail("ana@example.com"); got != "a***@example.com" {
		t.Fatalf("maskEmail = %q", got)
	}
}
