package adminsvc

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/services"
)

// An admin's help page is HTML: kept as a string, cleaned of anything that
// could run on the website, and listed with its kind for the dashboard.
func TestHelpPageConfig(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	actor := f.actorFor(f.admin(f.role(false, rbac.ConfigsManage)))
	store := &memoryConfigs{values: map[string]string{services.ConfigHelpPage: `"<p>Hi</p>"`}}
	svc := NewConfigService(store, nil, NewAuditor(impl.NewAuditRepository(f.db)))

	entries, err := svc.List(ctx)
	if err != nil || len(entries) != 1 || entries[0].Kind != "html" {
		t.Fatalf("entries = %+v, %v", entries, err)
	}

	for name, value := range map[string]string{
		"not a string": `{"html": "<p>x</p>"}`,
		"too long":     `"` + strings.Repeat("a", maxPageBytes+1) + `"`,
	} {
		if err := svc.Update(ctx, actor, services.ConfigHelpPage, json.RawMessage(value)); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}

	page := `<h1>Help</h1><p>Mail <a href="mailto:help@example.com">us</a></p><script>alert(1)</script>`
	raw, _ := json.Marshal(page)
	if err := svc.Update(ctx, actor, services.ConfigHelpPage, raw); err != nil {
		t.Fatal(err)
	}
	var saved string
	if err := json.Unmarshal([]byte(store.values[services.ConfigHelpPage]), &saved); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(saved, "<script") || !strings.Contains(saved, "<h1>Help</h1>") {
		t.Fatalf("saved %q", saved)
	}
}
