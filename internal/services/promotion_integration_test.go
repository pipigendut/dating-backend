package services

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

type promoFixture struct {
	*swipeFixture
	svc   *promotionService
	now   time.Time
	plans map[string]*entities.SubscriptionPlan
}

func newPromoFixture(t *testing.T) *promoFixture {
	f := &promoFixture{swipeFixture: newSwipeFixture(t), now: time.Now().Truncate(time.Second), plans: map[string]*entities.SubscriptionPlan{}}
	svc := NewPromotionService(f.db).(*promotionService)
	svc.now = func() time.Time { return f.now }
	f.svc = svc
	// Plans of their own, so other tests' data cannot interfere.
	for rank, name := range []string{"plus", "premium", "ultimate"} {
		p := &entities.SubscriptionPlan{Name: name + "-" + uuid.NewString()[:8], IsActive: true, Rank: rank + 1}
		if err := f.db.Create(p).Error; err != nil {
			t.Fatal(err)
		}
		f.plans[name] = p
	}
	return f
}

type promoSpec struct {
	trigger    entities.PromotionTrigger
	starts     *time.Time
	ends       *time.Time
	inactive   bool
	maxTotal   *int
	maxPerUser *int
	plan       string // a subscription reward of this plan
	days       int
	crushes    int
}

func n(v int) *int { return &v }

// promotion creates a promotion and, for a code promotion, a code for it.
func (f *promoFixture) promotion(spec promoSpec, codeMax *int) (*entities.Promotion, string) {
	f.t.Helper()
	if spec.trigger == "" {
		spec.trigger = entities.PromotionTriggerCode
	}
	p := &entities.Promotion{
		Name: "promo", Trigger: spec.trigger, StartsAt: spec.starts, EndsAt: spec.ends,
		IsActive: !spec.inactive, MaxTotal: spec.maxTotal, MaxPerUser: spec.maxPerUser,
	}
	if spec.plan != "" {
		id := f.plans[spec.plan].ID
		p.Rewards = append(p.Rewards, entities.PromotionReward{Kind: entities.RewardSubscription, PlanID: &id, Days: n(spec.days)})
	}
	if spec.crushes > 0 {
		crush := "crush"
		p.Rewards = append(p.Rewards, entities.PromotionReward{Kind: entities.RewardConsumable, ItemType: &crush, Amount: n(spec.crushes)})
	}
	if err := f.db.Create(p).Error; err != nil {
		f.t.Fatal(err)
	}
	// IsActive false would be skipped by gorm's default on create.
	f.db.Model(p).UpdateColumn("is_active", !spec.inactive)
	if spec.trigger != entities.PromotionTriggerCode {
		return p, ""
	}
	code := "CODE" + NormalizeCode(uuid.NewString()[:8])
	if err := f.db.Create(&entities.PromoCode{PromotionID: p.ID, Code: code, MaxRedemptions: codeMax, IsActive: true}).Error; err != nil {
		f.t.Fatal(err)
	}
	return p, code
}

func (f *promoFixture) subscription(u *entities.User) *entities.UserSubscription {
	f.t.Helper()
	var sub entities.UserSubscription
	if err := f.db.Preload("Plan").Where("user_id = ?", u.ID).First(&sub).Error; err != nil {
		f.t.Logf("subscription of %s: %v", u.FullName, err)
		return nil
	}
	return &sub
}

func (f *promoFixture) crushes(u *entities.User) int {
	f.t.Helper()
	var amount int
	f.db.Model(&entities.UserConsumable{}).Select("COALESCE(SUM(amount), 0)").Where("user_id = ? AND item_type = 'crush'", u.ID).Scan(&amount)
	return amount
}

func (f *promoFixture) subscribe(u *entities.User, plan string, until time.Time) {
	f.t.Helper()
	sub := entities.UserSubscription{UserID: u.ID, PlanID: f.plans[plan].ID, StartedAt: f.now.Add(-24 * time.Hour), ExpiredAt: until, IsActive: true, Source: entities.SubscriptionPaid}
	if err := f.db.Create(&sub).Error; err != nil {
		f.t.Fatal(err)
	}
}

func TestRedeemingACodeGivesItsRewards(t *testing.T) {
	ctx := context.Background()
	f := newPromoFixture(t)
	u := f.user("ayu")
	p, code := f.promotion(promoSpec{plan: "ultimate", days: 30, crushes: 10}, nil)

	// Typed in any case, with spaces.
	r, _, err := f.svc.Redeem(ctx, u.ID, "  "+string([]rune(code)[:4])+" "+lower(string([]rune(code)[4:]))+" ")
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Rewards) != 2 || r.Rewards[0].Plan != f.plans["ultimate"].Name || r.Rewards[1].Amount != 10 {
		t.Fatalf("granted %+v", r.Rewards)
	}

	sub := f.subscription(u)
	if sub == nil || sub.PlanID != f.plans["ultimate"].ID || !sub.ExpiredAt.Equal(f.now.AddDate(0, 0, 30)) {
		t.Fatalf("subscription %+v, want ultimate until now + 30 days", sub)
	}
	if sub.Source != entities.SubscriptionPromo || sub.PromotionID == nil || *sub.PromotionID != p.ID {
		t.Fatalf("subscription source %q / %v, want the promotion", sub.Source, sub.PromotionID)
	}
	if c := f.crushes(u); c != 10 {
		t.Fatalf("crushes = %d, want 10", c)
	}
	var premium bool
	f.db.Raw("SELECT "+repository.RunningSubscription("?"), u.ID).Scan(&premium)
	if !premium {
		t.Fatal("the user is not premium")
	}
}

func lower(s string) string {
	out := []rune(s)
	for i, r := range out {
		if r >= 'A' && r <= 'Z' {
			out[i] = r + 32
		}
	}
	return string(out)
}

func TestCodesThatCannotBeRedeemed(t *testing.T) {
	ctx := context.Background()
	f := newPromoFixture(t)
	u := f.user("ayu")
	past, future := f.now.Add(-time.Hour), f.now.Add(time.Hour)

	_, inactive := f.promotion(promoSpec{inactive: true, crushes: 1}, nil)
	_, notYet := f.promotion(promoSpec{starts: &future, crushes: 1}, nil)
	_, over := f.promotion(promoSpec{ends: &past, crushes: 1}, nil)
	_, offCode := f.promotion(promoSpec{crushes: 1}, nil)
	f.db.Model(&entities.PromoCode{}).Where("code = ?", offCode).UpdateColumn("is_active", false)

	for name, code := range map[string]string{
		"unknown": "NOPE-NOPE", "too short": "AB", "promotion off": inactive,
		"not started": notYet, "ended": over, "code off": offCode,
	} {
		if _, _, err := f.svc.Redeem(ctx, u.ID, code); !errors.Is(err, ErrPromoCodeInvalid) {
			t.Errorf("%s: err = %v, want ErrPromoCodeInvalid", name, err)
		}
	}
	if c := f.crushes(u); c != 0 {
		t.Fatalf("a refused code gave %d crushes", c)
	}
}

func TestPromotionLimits(t *testing.T) {
	ctx := context.Background()
	f := newPromoFixture(t)
	a, b, c := f.user("a"), f.user("b"), f.user("c")

	// Once per user (the usual case).
	_, once := f.promotion(promoSpec{maxPerUser: n(1), crushes: 1}, nil)
	if _, _, err := f.svc.Redeem(ctx, a.ID, once); err != nil {
		t.Fatal(err)
	}
	if _, _, err := f.svc.Redeem(ctx, a.ID, once); !errors.Is(err, ErrPromoAlreadyRedeemed) {
		t.Fatalf("second use: err = %v", err)
	}
	if _, _, err := f.svc.Redeem(ctx, b.ID, once); err != nil {
		t.Fatalf("another user: %v", err)
	}

	// Several times per user.
	_, thrice := f.promotion(promoSpec{maxPerUser: n(3), crushes: 1}, nil)
	for i := 0; i < 3; i++ {
		if _, _, err := f.svc.Redeem(ctx, c.ID, thrice); err != nil {
			t.Fatalf("use %d: %v", i+1, err)
		}
	}
	if _, _, err := f.svc.Redeem(ctx, c.ID, thrice); !errors.Is(err, ErrPromoAlreadyRedeemed) {
		t.Fatalf("fourth use: err = %v", err)
	}

	// A total for everyone.
	_, firstTwo := f.promotion(promoSpec{maxTotal: n(2), crushes: 1}, nil)
	_, _, _ = f.svc.Redeem(ctx, a.ID, firstTwo) // only the limit matters here
	_, _, _ = f.svc.Redeem(ctx, b.ID, firstTwo) // only the limit matters here
	if _, _, err := f.svc.Redeem(ctx, c.ID, firstTwo); !errors.Is(err, ErrPromoUsedUp) {
		t.Fatalf("third claim of two: err = %v", err)
	}

	// A code with its own limit, under a promotion with none.
	_, codeOfOne := f.promotion(promoSpec{crushes: 1}, n(1))
	_, _, _ = f.svc.Redeem(ctx, a.ID, codeOfOne) // only the limit matters here
	if _, _, err := f.svc.Redeem(ctx, b.ID, codeOfOne); !errors.Is(err, ErrPromoUsedUp) {
		t.Fatalf("code used up: err = %v", err)
	}
}

// Claims run at the same time still respect the total.
func TestPromotionLimitHoldsUnderConcurrentClaims(t *testing.T) {
	ctx := context.Background()
	f := newPromoFixture(t)
	_, code := f.promotion(promoSpec{maxTotal: n(1), crushes: 1}, nil)
	users := make([]*entities.User, 20)
	for i := range users {
		users[i] = f.user(fmt.Sprintf("u%d", i))
	}

	var wg sync.WaitGroup
	var mu sync.Mutex
	won := 0
	for _, u := range users {
		wg.Add(1)
		go func(id uuid.UUID) {
			defer wg.Done()
			if _, _, err := f.svc.Redeem(ctx, id, code); err == nil {
				mu.Lock()
				won++
				mu.Unlock()
			}
		}(u.ID)
	}
	wg.Wait()
	if won != 1 {
		t.Fatalf("%d users claimed a promotion for one", won)
	}
}

func TestSubscriptionRewardsExtendAndNeverDowngrade(t *testing.T) {
	ctx := context.Background()
	f := newPromoFixture(t)
	upgrade, keep, lapsed := f.user("upgrade"), f.user("keep"), f.user("lapsed")
	inTen := f.now.AddDate(0, 0, 10)

	// Premium with 10 days left, given Ultimate for 30: Ultimate, 40 days.
	f.subscribe(upgrade, "premium", inTen)
	_, ultimate := f.promotion(promoSpec{plan: "ultimate", days: 30}, nil)
	if _, _, err := f.svc.Redeem(ctx, upgrade.ID, ultimate); err != nil {
		t.Fatal(err)
	}
	if sub := f.subscription(upgrade); sub.PlanID != f.plans["ultimate"].ID || !sub.ExpiredAt.Equal(inTen.AddDate(0, 0, 30)) {
		t.Fatalf("upgrade: %s until %v", sub.Plan.Name, sub.ExpiredAt)
	}

	// Ultimate with 10 days left, given Plus for 7: still Ultimate, 17 days.
	f.subscribe(keep, "ultimate", inTen)
	_, plus := f.promotion(promoSpec{plan: "plus", days: 7}, nil)
	r, _, err := f.svc.Redeem(ctx, keep.ID, plus)
	if err != nil {
		t.Fatal(err)
	}
	if sub := f.subscription(keep); sub.PlanID != f.plans["ultimate"].ID || !sub.ExpiredAt.Equal(inTen.AddDate(0, 0, 7)) {
		t.Fatalf("keep: %s until %v", sub.Plan.Name, sub.ExpiredAt)
	}
	if r.Rewards[0].Plan != f.plans["ultimate"].Name {
		t.Fatalf("the redemption says %q, want the plan the user now has", r.Rewards[0].Plan)
	}

	// An expired subscription: the days start now.
	f.subscribe(lapsed, "ultimate", f.now.Add(-time.Hour))
	if _, _, err := f.svc.Redeem(ctx, lapsed.ID, plus); err != nil {
		t.Fatal(err)
	}
	if sub := f.subscription(lapsed); sub.PlanID != f.plans["plus"].ID || !sub.ExpiredAt.Equal(f.now.AddDate(0, 0, 7)) {
		t.Fatalf("lapsed: %s until %v", sub.Plan.Name, sub.ExpiredAt)
	}
}

func TestRegistrationPromotionsAreGivenOnce(t *testing.T) {
	ctx := context.Background()
	f := newPromoFixture(t)
	past := f.now.Add(-time.Hour)
	// Isolate from other tests' registration promotions.
	f.db.Model(&entities.Promotion{}).Where("trigger = ?", entities.PromotionTriggerRegistration).UpdateColumn("is_active", false)
	f.promotion(promoSpec{trigger: entities.PromotionTriggerRegistration, plan: "premium", days: 14, crushes: 5}, nil)
	f.promotion(promoSpec{trigger: entities.PromotionTriggerRegistration, inactive: true, crushes: 100}, nil)
	f.promotion(promoSpec{trigger: entities.PromotionTriggerRegistration, ends: &past, crushes: 100}, nil)

	u := f.user("new")
	f.svc.GrantRegistration(ctx, u.ID)
	f.svc.GrantRegistration(ctx, u.ID)

	if c := f.crushes(u); c != 5 {
		t.Fatalf("crushes = %d, want 5 (once, from the running promotion only)", c)
	}
	if sub := f.subscription(u); sub == nil || sub.PlanID != f.plans["premium"].ID {
		t.Fatalf("subscription %+v, want premium", sub)
	}
}

// Using a crush or boost takes one, never more than there are, even at once.
func TestUsingAConsumableIsAtomic(t *testing.T) {
	ctx := context.Background()
	f := newPromoFixture(t)
	u := f.user("ayu")
	if err := f.db.Create(&entities.UserConsumable{UserID: u.ID, ItemType: "crush", Amount: 1}).Error; err != nil {
		t.Fatal(err)
	}
	repo := impl.NewSubscriptionRepository(f.db)

	var wg sync.WaitGroup
	var mu sync.Mutex
	used := 0
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, err := repo.UseConsumable(ctx, u.ID, "crush")
			if err != nil {
				t.Error(err)
			}
			if ok {
				mu.Lock()
				used++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if used != 1 || f.crushes(u) != 0 {
		t.Fatalf("used %d of 1, %d left", used, f.crushes(u))
	}
}
