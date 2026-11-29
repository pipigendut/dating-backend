package seeds

import (
	"testing"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/testdb"
)

// Every deploy re-seeds: what admins changed on a plan stays, and a feature
// they removed does not come back.
func TestReseedingKeepsAdminPlanEdits(t *testing.T) {
	tx := testdb.Open(t).Begin()
	defer tx.Rollback()
	if err := SeedMasterData(tx); err != nil {
		t.Fatal(err)
	}
	plus := uuid.MustParse("d0000000-0000-0000-0000-000000000001")
	var features int64
	tx.Model(&entities.SubscriptionPlanFeature{}).Where("plan_id = ?", plus).Count(&features)
	if features == 0 {
		t.Fatal("the Plus plan has no features")
	}

	// An admin renames the plan, switches it off and removes a feature.
	if err := tx.Model(&entities.SubscriptionPlan{}).Where("id = ?", plus).
		Updates(map[string]any{"name": "Plus Lite", "is_active": false}).Error; err != nil {
		t.Fatal(err)
	}
	if err := tx.Where("plan_id = ? AND feature_key = ?", plus, "hide_ads").Delete(&entities.SubscriptionPlanFeature{}).Error; err != nil {
		t.Fatal(err)
	}

	if err := SeedMasterData(tx); err != nil {
		t.Fatal(err)
	}
	var plan entities.SubscriptionPlan
	if err := tx.First(&plan, "id = ?", plus).Error; err != nil {
		t.Fatal(err)
	}
	if plan.Name != "Plus Lite" || plan.IsActive {
		t.Fatalf("re-seeding changed the plan: %q active=%v", plan.Name, plan.IsActive)
	}
	var back int64
	tx.Model(&entities.SubscriptionPlanFeature{}).Where("plan_id = ? AND feature_key = ?", plus, "hide_ads").Count(&back)
	if back != 0 {
		t.Fatal("re-seeding brought back a removed feature")
	}
}
