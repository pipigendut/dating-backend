package services

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

type announcementFixture struct {
	*swipeFixture
	svc *AnnouncementService
	now time.Time
	// names are the announcements this test created; other tests' are ignored.
	names map[uuid.UUID]string
}

func newAnnouncementFixture(t *testing.T) *announcementFixture {
	f := &announcementFixture{swipeFixture: newSwipeFixture(t), now: time.Now().Truncate(time.Second), names: map[uuid.UUID]string{}}
	f.svc = NewAnnouncementService(impl.NewAnnouncementRepository(f.db))
	f.svc.now = func() time.Time { return f.now }
	return f
}

// announcement creates a running announcement for everyone, shown once,
// changed by edit.
func (f *announcementFixture) announcement(name string, edit func(*entities.Announcement)) uuid.UUID {
	f.t.Helper()
	a := &entities.Announcement{
		Title: name, Frequency: entities.AnnouncementOnce, Audience: entities.AnnouncementAll, IsActive: true,
	}
	a.ID = uuid.New()
	if edit != nil {
		edit(a)
	}
	if err := f.db.Create(a).Error; err != nil {
		f.t.Fatal(err)
	}
	f.names[a.ID] = name
	return a.ID
}

// due lists the names of this test's announcements due for the user, in order.
func (f *announcementFixture) due(u *entities.User) []string {
	f.t.Helper()
	items, err := f.svc.Due(context.Background(), u.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	names := []string{}
	for _, a := range items {
		if name, ok := f.names[a.ID]; ok {
			names = append(names, name)
		}
	}
	return names
}

func (f *announcementFixture) seen(u *entities.User, id uuid.UUID) {
	f.t.Helper()
	if err := f.svc.MarkSeen(context.Background(), u.ID, id); err != nil {
		f.t.Fatal(err)
	}
}

func (f *announcementFixture) registeredAgo(u *entities.User, d time.Duration) {
	f.t.Helper()
	if err := f.db.Exec("UPDATE users SET created_at = ? WHERE id = ?", f.now.Add(-d), u.ID).Error; err != nil {
		f.t.Fatal(err)
	}
}

func (f *announcementFixture) subscribe(u *entities.User, until time.Time) {
	f.t.Helper()
	plan := &entities.SubscriptionPlan{Name: "plan-" + uuid.NewString()[:8], IsActive: true, Rank: 1}
	if err := f.db.Create(plan).Error; err != nil {
		f.t.Fatal(err)
	}
	sub := entities.UserSubscription{UserID: u.ID, PlanID: plan.ID, StartedAt: f.now.Add(-30 * 24 * time.Hour), ExpiredAt: until, IsActive: true, Source: entities.SubscriptionPaid}
	if err := f.db.Create(&sub).Error; err != nil {
		f.t.Fatal(err)
	}
}

func forAudience(a entities.AnnouncementAudience) func(*entities.Announcement) {
	return func(x *entities.Announcement) { x.Audience = a }
}

func shown(fr entities.AnnouncementFrequency) func(*entities.Announcement) {
	return func(x *entities.Announcement) { x.Frequency = fr }
}

func wantNames(t *testing.T, label string, got []string, expected ...string) {
	t.Helper()
	if expected == nil {
		expected = []string{}
	}
	if !reflect.DeepEqual(got, expected) {
		t.Errorf("%s: got %v, want %v", label, got, expected)
	}
}

func TestAnnouncementAudiences(t *testing.T) {
	f := newAnnouncementFixture(t)
	f.announcement("all", nil)
	f.announcement("free", forAudience(entities.AnnouncementFree))
	f.announcement("premium", forAudience(entities.AnnouncementPremium))
	f.announcement("new", forAudience(entities.AnnouncementNewUsers))

	free := f.user("free")
	f.registeredAgo(free, 30*24*time.Hour)
	premium := f.user("premium")
	f.registeredAgo(premium, 30*24*time.Hour)
	f.subscribe(premium, f.now.Add(24*time.Hour))
	lapsed := f.user("lapsed") // a subscription that has run out is free
	f.registeredAgo(lapsed, 30*24*time.Hour)
	f.subscribe(lapsed, f.now.Add(-time.Hour))
	newcomer := f.user("newcomer")
	f.registeredAgo(newcomer, (entities.NewUserDays*24-1)*time.Hour)
	almostNew := f.user("almost new")
	f.registeredAgo(almostNew, (entities.NewUserDays*24+1)*time.Hour)
	newPremium := f.user("new premium")
	f.registeredAgo(newPremium, time.Hour)
	f.subscribe(newPremium, f.now.Add(24*time.Hour))

	wantNames(t, "free", sorted(f.due(free)), "all", "free")
	wantNames(t, "premium", sorted(f.due(premium)), "all", "premium")
	wantNames(t, "lapsed", sorted(f.due(lapsed)), "all", "free")
	wantNames(t, "newcomer", sorted(f.due(newcomer)), "all", "free", "new")
	wantNames(t, "almost new", sorted(f.due(almostNew)), "all", "free")
	wantNames(t, "new premium", sorted(f.due(newPremium)), "all", "new", "premium")
}

func TestAnnouncementFrequencies(t *testing.T) {
	f := newAnnouncementFixture(t)
	once := f.announcement("once", nil)
	daily := f.announcement("daily", shown(entities.AnnouncementDaily))
	always := f.announcement("always", shown(entities.AnnouncementEveryOpen))
	u, other := f.user("u"), f.user("other")

	wantNames(t, "before seeing any", f.due(u), "always", "daily", "once")
	f.seen(u, once)
	f.seen(u, daily)
	f.seen(u, always)
	wantNames(t, "right after", f.due(u), "always")
	wantNames(t, "another user", f.due(other), "always", "daily", "once")

	f.now = f.now.Add(24*time.Hour - time.Second)
	wantNames(t, "almost a day later", f.due(u), "always")
	f.now = f.now.Add(time.Second)
	wantNames(t, "a day later", f.due(u), "always", "daily")

	// Seeing it again starts the day over.
	f.seen(u, daily)
	f.now = f.now.Add(12 * time.Hour)
	wantNames(t, "half a day after seeing it again", f.due(u), "always")
	f.now = f.now.Add(30 * 24 * time.Hour)
	wantNames(t, "a month later", f.due(u), "always", "daily")
}

func TestAnnouncementPeriodAndActive(t *testing.T) {
	f := newAnnouncementFixture(t)
	past, future := f.now.Add(-time.Hour), f.now.Add(time.Hour)
	now := f.now
	f.announcement("open", nil)
	f.announcement("paused", func(a *entities.Announcement) { a.IsActive = false })
	f.announcement("scheduled", func(a *entities.Announcement) { a.StartsAt = &future })
	f.announcement("started", func(a *entities.Announcement) { a.StartsAt = &now })
	f.announcement("running", func(a *entities.Announcement) { a.StartsAt, a.EndsAt = &past, &future })
	f.announcement("ended", func(a *entities.Announcement) { a.EndsAt = &past })
	f.announcement("ends now", func(a *entities.Announcement) { a.EndsAt = &now })
	u := f.user("u")

	wantNames(t, "now", sorted(f.due(u)), "open", "running", "started")

	f.now = future
	wantNames(t, "an hour later", sorted(f.due(u)), "open", "scheduled", "started")
}

func TestAnnouncementOrder(t *testing.T) {
	f := newAnnouncementFixture(t)
	at := func(priority int, created time.Time) func(*entities.Announcement) {
		return func(a *entities.Announcement) { a.Priority, a.CreatedAt = priority, created }
	}
	f.announcement("low new", at(0, f.now))
	f.announcement("high old", at(10, f.now.Add(-48*time.Hour)))
	f.announcement("high new", at(10, f.now.Add(-time.Hour)))
	f.announcement("negative", at(-5, f.now))
	f.announcement("low old", at(0, f.now.Add(-time.Hour)))

	wantNames(t, "order", f.due(f.user("u")), "high new", "high old", "low new", "low old", "negative")
}

func TestMarkingAnAnnouncementSeenIsIdempotent(t *testing.T) {
	ctx := context.Background()
	f := newAnnouncementFixture(t)
	id := f.announcement("once", nil)
	u := f.user("u")

	f.seen(u, id)
	first := f.now
	f.now = f.now.Add(time.Hour)
	f.seen(u, id)

	var views []entities.AnnouncementView
	if err := f.db.Where("announcement_id = ?", id).Find(&views).Error; err != nil {
		t.Fatal(err)
	}
	if len(views) != 1 || views[0].UserID != u.ID || !views[0].SeenAt.After(first) {
		t.Fatalf("views = %+v, want one moved to the second time", views)
	}
	wantNames(t, "after seeing it twice", f.due(u))

	if err := f.svc.MarkSeen(ctx, u.ID, uuid.New()); !errors.Is(err, ErrAnnouncementNotFound) {
		t.Fatalf("an unknown announcement: %v", err)
	}

	// Deleting the announcement deletes its views.
	if err := impl.NewAnnouncementRepository(f.db).Delete(ctx, id); err != nil {
		t.Fatal(err)
	}
	var n int64
	f.db.Model(&entities.AnnouncementView{}).Where("announcement_id = ?", id).Count(&n)
	if n != 0 {
		t.Fatalf("%d views left after deleting the announcement", n)
	}
}

func sorted(in []string) []string {
	out := slices.Clone(in)
	slices.Sort(out)
	return out
}
