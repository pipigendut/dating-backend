package adminsvc

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"testing"

	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/services"
)

// The media storage configs offer, and accept, only the storages configured
// on the server.
func TestMediaStorageConfig(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	actor := f.actorFor(f.admin(f.role(false, rbac.ConfigsManage)))
	store := &memoryConfigs{values: map[string]string{
		services.ConfigMediaPublicStorage:  `"main"`,
		services.ConfigMediaPrivateStorage: `"main"`,
	}}
	svc := NewConfigService(store, nil, NewAuditor(impl.NewAuditRepository(f.db))).
		WithStorages(func() []string { return []string{"main", "r2"} })

	entries, err := svc.List(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if !reflect.DeepEqual(e.Options, []string{"main", "r2"}) {
			t.Fatalf("%s options = %v, want the configured storages", e.Key, e.Options)
		}
	}

	if err := svc.Update(ctx, actor, services.ConfigMediaPublicStorage, json.RawMessage(`"archive"`)); !errors.Is(err, ErrValidation) {
		t.Fatalf("a storage the server does not have: err = %v", err)
	}
	if err := svc.Update(ctx, actor, services.ConfigMediaPublicStorage, json.RawMessage(`"r2"`)); err != nil {
		t.Fatal(err)
	}
	if store.values[services.ConfigMediaPublicStorage] != `"r2"` || store.values[services.ConfigMediaPrivateStorage] != `"main"` {
		t.Fatalf("stored %v", store.values)
	}
}
