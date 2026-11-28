package adminsvc

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/pipigendut/dating-backend/internal/providers/email"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/services"
)

// fakeMail has Resend and Brevo configured.
type fakeMail struct{ tested []string }

func (m *fakeMail) Configured() []string { return []string{email.Brevo, email.Resend} }
func (m *fakeMail) SendTest(_ context.Context, to, provider string) (string, string, error) {
	if provider == email.ZeptoMail {
		return "", "", services.ErrNoEmailProvider
	}
	m.tested = append(m.tested, to)
	return provider, "id-1", nil
}

func TestEmailProviderConfig(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	actor := f.actorFor(f.admin(f.role(false, rbac.ConfigsManage)))
	store := &memoryConfigs{values: map[string]string{
		services.ConfigEmailProvider:         `"resend"`,
		services.ConfigEmailFallbackProvider: `"none"`,
	}}
	mail := &fakeMail{}
	svc := NewConfigService(store, nil, NewAuditor(impl.NewAuditRepository(f.db))).WithEmail(mail)

	entries, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	options := map[string][]string{}
	for _, e := range entries {
		options[e.Key] = e.Options
	}
	if got := options[services.ConfigEmailProvider]; !reflect.DeepEqual(got, []string{email.Resend, email.Brevo}) {
		t.Fatalf("provider options = %v, want only the configured ones", got)
	}
	if got := options[services.ConfigEmailFallbackProvider]; !reflect.DeepEqual(got, []string{"none", email.Resend, email.Brevo}) {
		t.Fatalf("fallback options = %v", got)
	}

	if err := svc.Update(ctx, actor, services.ConfigEmailProvider, json.RawMessage(`"zeptomail"`)); !errors.Is(err, ErrValidation) {
		t.Fatalf("a provider without credentials: err = %v", err)
	}
	if err := svc.Update(ctx, actor, services.ConfigEmailProvider, json.RawMessage(`"brevo"`)); err != nil {
		t.Fatal(err)
	}
	if store.values[services.ConfigEmailProvider] != `"brevo"` {
		t.Fatalf("stored %s", store.values[services.ConfigEmailProvider])
	}

	if _, _, err := svc.SendTestEmail(ctx, actor, "admin@example.com", email.ZeptoMail); !errors.Is(err, ErrValidation) {
		t.Fatalf("testing an unconfigured provider: err = %v", err)
	}
	used, id, err := svc.SendTestEmail(ctx, actor, "admin@example.com", email.Brevo)
	if err != nil || used != email.Brevo || id != "id-1" || len(mail.tested) != 1 {
		t.Fatalf("test email: %q %q %v", used, id, err)
	}
}
