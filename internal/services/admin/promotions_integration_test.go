package adminsvc

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/rbac"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/services"
)

func (f *fixture) promotionService() *PromotionService {
	return NewPromotionService(impl.NewPromotionRepository(f.db), impl.NewCatalogRepository(f.db), NewAuditor(impl.NewAuditRepository(f.db)))
}

func (f *fixture) plan() *entities.SubscriptionPlan {
	f.t.Helper()
	p := &entities.SubscriptionPlan{Name: "plan-" + uuid.NewString()[:8], IsActive: true, Rank: 2}
	if err := f.db.Create(p).Error; err != nil {
		f.t.Fatal(err)
	}
	return p
}

func intp(v int) *int { return &v }

func validPromotion(planID uuid.UUID) SavePromotionInput {
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	end := start.Add(30 * 24 * time.Hour)
	return SavePromotionInput{
		Name: " Launch week ", Description: "Thanks for joining", Trigger: entities.PromotionTriggerCode,
		StartsAt: &start, EndsAt: &end, IsActive: true, MaxPerUser: intp(1),
		Rewards: []RewardInput{
			{Kind: entities.RewardSubscription, PlanID: &planID, Days: 7},
			{Kind: entities.RewardConsumable, ItemType: "Crush", Amount: 5},
		},
	}
}

func TestAdminPromotions(t *testing.T) {
	ctx := context.Background()
	f := newFixture(t)
	svc := f.promotionService()
	admin := f.actorFor(f.admin(f.role(false, rbac.PromotionsView, rbac.PromotionsManage)))
	plan := f.plan()

	// Validation.
	for name, mutate := range map[string]func(*SavePromotionInput){
		"no name":             func(in *SavePromotionInput) { in.Name = " " },
		"no rewards":          func(in *SavePromotionInput) { in.Rewards = nil },
		"an unknown plan":     func(in *SavePromotionInput) { id := uuid.New(); in.Rewards[0].PlanID = &id },
		"zero days":           func(in *SavePromotionInput) { in.Rewards[0].Days = 0 },
		"too many days":       func(in *SavePromotionInput) { in.Rewards[0].Days = 3651 },
		"an unknown item":     func(in *SavePromotionInput) { in.Rewards[1].ItemType = "superlike" },
		"a zero amount":       func(in *SavePromotionInput) { in.Rewards[1].Amount = 0 },
		"too large an amount": func(in *SavePromotionInput) { in.Rewards[1].Amount = 1001 },
		"an unknown kind":     func(in *SavePromotionInput) { in.Rewards[1].Kind = "cash" },
		"ends before start":   func(in *SavePromotionInput) { in.EndsAt = in.StartsAt },
		"a zero total limit":  func(in *SavePromotionInput) { in.MaxTotal = intp(0) },
		"a zero user limit":   func(in *SavePromotionInput) { in.MaxPerUser = intp(0) },
		"an unknown trigger":  func(in *SavePromotionInput) { in.Trigger = "signup" },
	} {
		in := validPromotion(plan.ID)
		mutate(&in)
		if _, err := svc.Create(ctx, admin, in); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}

	// Create with both reward kinds.
	d, err := svc.Create(ctx, admin, validPromotion(plan.ID))
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "Launch week" || d.Status != PromotionRunning || len(d.Rewards) != 2 || d.RedemptionCount != 0 {
		t.Fatalf("created = %+v", d.Promotion)
	}
	for _, r := range d.Rewards {
		switch r.Kind {
		case entities.RewardSubscription:
			if r.Plan == nil || r.Plan.Name != plan.Name || *r.Days != 7 {
				t.Errorf("subscription reward = %+v", r)
			}
		case entities.RewardConsumable:
			if *r.ItemType != "crush" || *r.Amount != 5 {
				t.Errorf("consumable reward = %+v", r)
			}
		}
	}
	id := d.ID

	// The trigger cannot change; rewards are replaced as a whole.
	in := validPromotion(plan.ID)
	in.Trigger = entities.PromotionTriggerRegistration
	if _, err := svc.Update(ctx, admin, id, in); !errors.Is(err, ErrValidation) {
		t.Fatalf("changing the trigger: %v", err)
	}
	in = validPromotion(plan.ID)
	in.Name, in.Rewards = "Launch", in.Rewards[1:]
	if d, err = svc.Update(ctx, admin, id, in); err != nil || d.Name != "Launch" || len(d.Rewards) != 1 {
		t.Fatalf("update: %+v, %v", d, err)
	}

	// A custom code, normalised; the same code again is refused.
	codes, err := svc.CreateCodes(ctx, admin, id, CreateCodesInput{Code: " launch-" + strings.ToLower(uuid.NewString()[:6]) + " "})
	if err != nil || len(codes) != 1 {
		t.Fatalf("custom code: %v", err)
	}
	custom := codes[0]
	if custom.Code != strings.ToUpper(custom.Code) || strings.Contains(custom.Code, " ") {
		t.Fatalf("custom code %q is not normalised", custom.Code)
	}
	if _, err := svc.CreateCodes(ctx, admin, id, CreateCodesInput{Code: strings.ToLower(custom.Code)}); !errors.Is(err, ErrConflict) {
		t.Fatalf("a duplicate code: %v", err)
	}
	for name, bad := range map[string]CreateCodesInput{
		"a short code":        {Code: "AB1"},
		"a code with a dot":   {Code: "LAUNCH.25"},
		"a zero limit":        {Code: "LIMITZERO", MaxRedemptions: intp(0)},
		"both code and count": {Code: "BOTHCODE", Count: 2, Length: 6},
		"too many codes":      {Count: 1001, Length: 8},
		"a short length":      {Count: 2, Length: 3},
		"a bad prefix":        {Count: 2, Length: 6, Prefix: "A/B"},
	} {
		if _, err := svc.CreateCodes(ctx, admin, id, bad); !errors.Is(err, ErrValidation) {
			t.Errorf("%s: %v, want a validation error", name, err)
		}
	}

	// Generated codes: unique, prefixed, normalised, as many as asked.
	prefix := "gen" + strings.ToLower(uuid.NewString()[:4]) + "-"
	generated, err := svc.CreateCodes(ctx, admin, id, CreateCodesInput{Count: 200, Length: 6, Prefix: prefix, MaxRedemptions: intp(3)})
	if err != nil {
		t.Fatal(err)
	}
	if len(generated) != 200 {
		t.Fatalf("generated %d codes, want 200", len(generated))
	}
	seen := map[string]bool{}
	for _, c := range generated {
		random := strings.TrimPrefix(c.Code, strings.ToUpper(prefix))
		if seen[c.Code] || len(random) != 6 || random == c.Code || strings.ContainsAny(random, "0O1I") || *c.MaxRedemptions != 3 {
			t.Fatalf("generated code %q (max %v)", c.Code, c.MaxRedemptions)
		}
		seen[c.Code] = true
	}
	if d, _ = svc.Get(ctx, id); len(d.Codes) != 201 {
		t.Fatalf("the promotion has %d codes, want 201", len(d.Codes))
	}

	// A redemption made in the app shows in the list and the counts.
	app := services.NewPromotionService(f.db)
	alice, bob := f.appUser("Alice"), f.appUser("Bob")
	if _, _, err := app.Redeem(ctx, alice.ID, strings.ToLower(custom.Code)); err != nil {
		t.Fatal(err)
	}
	rows, total, err := svc.Redemptions(ctx, id, repository.Page{})
	if err != nil || total != 1 {
		t.Fatalf("redemptions: %d, %v", total, err)
	}
	r := rows[0]
	if r.UserID != alice.ID || r.UserName != "Alice" || r.Code == nil || *r.Code != custom.Code ||
		len(r.Rewards) != 1 || r.Rewards[0].ItemType != "crush" || r.Rewards[0].Amount != 5 {
		t.Fatalf("redemption = %+v", r)
	}
	if d, _ = svc.Get(ctx, id); d.RedemptionCount != 1 || d.CodeRedemptions[custom.ID] != 1 {
		t.Fatalf("counts: %d, %v", d.RedemptionCount, d.CodeRedemptions)
	}
	list, _, err := svc.List(ctx, repository.Page{Size: 100})
	if err != nil {
		t.Fatal(err)
	}
	var listed *PromotionSummary
	for i := range list {
		if list[i].ID == id {
			listed = &list[i]
		}
	}
	if listed == nil || listed.RedemptionCount != 1 || listed.CodeCount != 201 || listed.Status != PromotionRunning {
		t.Fatalf("listed = %+v", listed)
	}

	// A code turned off cannot be redeemed.
	code, redemptions, err := svc.UpdateCode(ctx, admin, id, custom.ID, UpdateCodeInput{IsActive: false})
	if err != nil || code.IsActive || redemptions != 1 {
		t.Fatalf("deactivating: %+v, %d, %v", code, redemptions, err)
	}
	if _, _, err := app.Redeem(ctx, bob.ID, custom.Code); !errors.Is(err, services.ErrPromoCodeInvalid) {
		t.Fatalf("redeeming a deactivated code: %v", err)
	}
	if _, _, err := svc.UpdateCode(ctx, admin, uuid.New(), custom.ID, UpdateCodeInput{IsActive: true}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a code of another promotion: %v", err)
	}

	// Pausing shows as paused; times show as scheduled and ended.
	in = validPromotion(plan.ID)
	in.IsActive = false
	if d, err = svc.Update(ctx, admin, id, in); err != nil || d.Status != PromotionPaused || d.IsActive {
		t.Fatalf("pausing: %v, %v", d.Status, err)
	}
	in = validPromotion(plan.ID)
	later := time.Now().Add(time.Hour)
	in.StartsAt, in.EndsAt = &later, nil
	if d, err = svc.Update(ctx, admin, id, in); err != nil || d.Status != PromotionScheduled {
		t.Fatalf("scheduled: %v, %v", d.Status, err)
	}
	earlier := time.Now().Add(-time.Minute)
	in.StartsAt, in.EndsAt = nil, &earlier
	if d, err = svc.Update(ctx, admin, id, in); err != nil || d.Status != PromotionEnded {
		t.Fatalf("ended: %v, %v", d.Status, err)
	}

	// A registration promotion has no codes; created paused, it stays paused.
	reg := validPromotion(plan.ID)
	reg.Trigger, reg.IsActive = entities.PromotionTriggerRegistration, false
	rd, err := svc.Create(ctx, admin, reg)
	if err != nil || rd.IsActive {
		t.Fatalf("registration promotion: %+v, %v", rd, err)
	}
	if _, err := svc.CreateCodes(ctx, admin, rd.ID, CreateCodesInput{Code: "REGCODE1"}); !errors.Is(err, ErrValidation) {
		t.Fatalf("a code for a registration promotion: %v", err)
	}
	if _, err := svc.Get(ctx, uuid.New()); !errors.Is(err, ErrNotFound) {
		t.Fatalf("an unknown promotion: %v", err)
	}

	for action, want := range map[string]int64{
		ActionPromotionCreate: 1, ActionPromotionUpdate: 4, ActionPromotionCodesCreate: 2, ActionPromotionCodeUpdate: 1,
	} {
		if n := f.auditCount(action, id.String()); n != want {
			t.Errorf("audit %s = %d, want %d", action, n, want)
		}
	}
}
