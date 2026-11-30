package services

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/testdb"
	"gorm.io/gorm"
)

// These tests run the swipe and match logic against a real PostgreSQL database
// (see internal/testdb). They are skipped when TEST_DATABASE_URL is not set.

// fakeSubscription stands in for monetization: a per-user crush balance and
// the users whose plan includes rewind.
type fakeSubscription struct {
	SubscriptionService
	crushes   map[uuid.UUID]int
	rewind    map[uuid.UUID]bool
	unlimited map[uuid.UUID]bool // unlimited likes
	passport  map[uuid.UUID]bool
	seeLikes  map[uuid.UUID]bool
}

func (s *fakeSubscription) HasFeature(_ context.Context, userID uuid.UUID, key string) (bool, interface{}, error) {
	ok := (key == FeatureRewind && s.rewind[userID]) || (key == FeatureUnlimitedLikes && s.unlimited[userID]) ||
		(key == FeaturePassportMode && s.passport[userID]) || (key == FeatureSeeLikes && s.seeLikes[userID])
	return ok, ok, nil
}

func (s *fakeSubscription) UseConsumable(_ context.Context, userID uuid.UUID, kind string) (bool, error) {
	if kind != "crush" || s.crushes[userID] <= 0 {
		return false, nil
	}
	s.crushes[userID]--
	return true, nil
}

func (s *fakeSubscription) IsBoosted(context.Context, uuid.UUID) (bool, *time.Time, error) {
	return false, nil, nil
}

type swipeFixture struct {
	t    *testing.T
	db   *gorm.DB
	svc  SwipeService
	subs *fakeSubscription
}

func newSwipeFixture(t *testing.T) *swipeFixture {
	t.Helper()
	db := testdb.Open(t)
	subs := &fakeSubscription{crushes: map[uuid.UUID]int{}, rewind: map[uuid.UUID]bool{}, passport: map[uuid.UUID]bool{}, seeLikes: map[uuid.UUID]bool{}}
	svc := NewSwipeService(
		db,
		newTestConfig(nil),
		nil, // chat service: not used by the paths under test
		subs,
		nil, // notifications: optional
		impl.NewSwipeRepository(db),
		impl.NewUserRepo(db),
		impl.NewEntityRepository(db),
		impl.NewGroupRepository(db),
		fakePreviews{},
	)
	return &swipeFixture{t: t, db: db, svc: svc, subs: subs}
}

// user creates a user with its own entity.
func (f *swipeFixture) user(name string) *entities.User {
	f.t.Helper()
	email := fmt.Sprintf("%s-%s@example.test", name, uuid.NewString()[:8])
	u := &entities.User{
		Email:        &email,
		FullName:     name,
		Status:       entities.UserStatusActive,
		DateOfBirth:  time.Date(1995, 1, 1, 0, 0, 0, 0, time.UTC),
		LastActiveAt: time.Now(),
	}
	u.ID = uuid.New()
	if err := impl.NewUserRepo(f.db).CreateWithRelations(u); err != nil {
		f.t.Fatalf("create user %s: %v", name, err)
	}
	return u
}

// group creates a group with its own entity and the given members.
func (f *swipeFixture) group(name string, members ...*entities.User) *entities.Group {
	f.t.Helper()
	ent := &entities.Entity{Type: entities.EntityTypeGroup}
	if err := f.db.Create(ent).Error; err != nil {
		f.t.Fatal(err)
	}
	g := &entities.Group{EntityID: ent.ID, Name: name, CreatedBy: members[0].ID}
	if err := f.db.Create(g).Error; err != nil {
		f.t.Fatal(err)
	}
	for _, m := range members {
		if err := f.db.Create(&entities.GroupMember{GroupID: g.ID, UserID: m.ID}).Error; err != nil {
			f.t.Fatal(err)
		}
	}
	return g
}

func (f *swipeFixture) swipe(as *entities.User, from, to uuid.UUID, dir entities.SwipeDirection) (*entities.Match, error) {
	match, _, err := f.svc.CreateSwipe(context.Background(), as.ID, from, to, dir)
	return match, err
}

func (f *swipeFixture) count(query string, args ...any) int64 {
	f.t.Helper()
	var n int64
	if err := f.db.Raw(query, args...).Scan(&n).Error; err != nil {
		f.t.Fatal(err)
	}
	return n
}

func (f *swipeFixture) matches(a, b uuid.UUID) int64 {
	return f.count(`SELECT count(*) FROM matches WHERE (entity1_id = ? AND entity2_id = ?) OR (entity1_id = ? AND entity2_id = ?)`, a, b, b, a)
}

func TestSwipeMutualLikeCreatesMatchAndConversation(t *testing.T) {
	f := newSwipeFixture(t)
	alice, bob := f.user("alice"), f.user("bob")

	match, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike)
	if err != nil || match != nil {
		t.Fatalf("first like: match = %v, err = %v; want no match yet", match, err)
	}
	if f.matches(alice.EntityID, bob.EntityID) != 0 {
		t.Fatal("a one-sided like created a match")
	}

	match, err = f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionLike)
	if err != nil || match == nil {
		t.Fatalf("like back: match = %v, err = %v; want a match", match, err)
	}
	if f.matches(alice.EntityID, bob.EntityID) != 1 {
		t.Fatal("the mutual like did not produce exactly one match")
	}

	// The match comes with a conversation both of them are in.
	participants := f.count(`SELECT count(*) FROM conversation_participants cp JOIN conversations c ON c.id = cp.conversation_id
		WHERE c.entity_id = ? AND cp.user_id IN (?, ?)`, match.ID, alice.ID, bob.ID)
	if participants != 2 {
		t.Fatalf("conversation participants = %d, want both users", participants)
	}
}

func TestSwipePassDoesNotMatchAndClearsTheirLike(t *testing.T) {
	f := newSwipeFixture(t)
	alice, bob := f.user("alice"), f.user("bob")

	if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatal(err)
	}
	match, err := f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionPass)
	if err != nil || match != nil {
		t.Fatalf("pass: match = %v, err = %v; want neither", match, err)
	}
	if f.matches(alice.EntityID, bob.EntityID) != 0 {
		t.Fatal("passing created a match")
	}
	// Passing on someone who liked you removes them from your "likes you" list.
	if n := f.count(`SELECT count(*) FROM swipes WHERE swiper_entity_id = ? AND swiped_entity_id = ?`, alice.EntityID, bob.EntityID); n != 0 {
		t.Fatalf("alice's like is still there after bob passed (%d)", n)
	}
}

func TestSwipeCrushNeedsBalance(t *testing.T) {
	f := newSwipeFixture(t)
	alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")

	if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionCrush); !errors.Is(err, ErrInsufficientCrushBalance) {
		t.Fatalf("crush without balance: err = %v, want ErrInsufficientCrushBalance", err)
	}
	if n := f.count(`SELECT count(*) FROM swipes WHERE swiper_entity_id = ?`, alice.EntityID); n != 0 {
		t.Fatal("a crush without balance was recorded")
	}

	f.subs.crushes[alice.ID] = 1
	if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionCrush); err != nil {
		t.Fatalf("crush with balance: %v", err)
	}
	if f.subs.crushes[alice.ID] != 0 {
		t.Fatal("the crush was not deducted from the balance")
	}
	if _, err := f.swipe(alice, alice.EntityID, carol.EntityID, entities.SwipeDirectionCrush); !errors.Is(err, ErrInsufficientCrushBalance) {
		t.Fatalf("second crush on an empty balance: err = %v, want ErrInsufficientCrushBalance", err)
	}
}

func TestSwipeOnlyAsAnEntityYouBelongTo(t *testing.T) {
	f := newSwipeFixture(t)
	alice, bob, mallory := f.user("alice"), f.user("bob"), f.user("mallory")

	if _, err := f.swipe(mallory, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike); !errors.Is(err, ErrNotEntityOwner) {
		t.Fatalf("swiping as another user: err = %v, want ErrNotEntityOwner", err)
	}

	group := f.group("double date", alice, bob)
	target := f.user("target")
	if _, err := f.swipe(alice, group.EntityID, target.EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatalf("a member swiping as the group: %v", err)
	}
	if _, err := f.swipe(mallory, group.EntityID, target.EntityID, entities.SwipeDirectionLike); !errors.Is(err, ErrNotEntityOwner) {
		t.Fatalf("a non-member swiping as the group: err = %v, want ErrNotEntityOwner", err)
	}
}

func TestDeleteMatch(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, bob, mallory := f.user("alice"), f.user("bob"), f.user("mallory")

	if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatal(err)
	}
	match, err := f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionLike)
	if err != nil || match == nil {
		t.Fatalf("setup match: %v %v", match, err)
	}

	if err := f.svc.DeleteMatch(ctx, mallory.ID, alice.EntityID, bob.EntityID); !errors.Is(err, ErrNotEntityOwner) {
		t.Fatalf("a third user unmatching them: err = %v, want ErrNotEntityOwner", err)
	}
	if f.matches(alice.EntityID, bob.EntityID) != 1 {
		t.Fatal("the match was removed by someone outside it")
	}

	if err := f.svc.DeleteMatch(ctx, mallory.ID, mallory.EntityID, bob.EntityID); !errors.Is(err, ErrMatchNotFound) {
		t.Fatalf("unmatching without a match: err = %v, want ErrMatchNotFound", err)
	}
	if n := f.count(`SELECT count(*) FROM entity_unmatches WHERE target_entity_id = ?`, bob.EntityID); n != 0 {
		t.Fatal("an unmatch penalty was recorded without a match")
	}

	if err := f.svc.DeleteMatch(ctx, alice.ID, alice.EntityID, bob.EntityID); err != nil {
		t.Fatalf("alice unmatching bob: %v", err)
	}
	if f.matches(alice.EntityID, bob.EntityID) != 0 {
		t.Fatal("the match is still there")
	}
	if n := f.count(`SELECT count(*) FROM conversations WHERE entity_id = ?`, match.ID); n != 0 {
		t.Fatal("the conversation outlived the match")
	}
	if n := f.count(`SELECT count(*) FROM swipes WHERE swiper_entity_id IN (?, ?) AND swiped_entity_id IN (?, ?)`,
		alice.EntityID, bob.EntityID, alice.EntityID, bob.EntityID); n != 0 {
		t.Fatal("their likes outlived the match")
	}
	if n := f.count(`SELECT count(*) FROM entity_unmatches WHERE swiper_entity_id = ? AND target_entity_id = ?`, alice.EntityID, bob.EntityID); n != 1 {
		t.Fatalf("unmatch records = %d, want 1", n)
	}
}

func TestUnlike(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, bob, mallory := f.user("alice"), f.user("bob"), f.user("mallory")

	if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatal(err)
	}
	likes := func() int64 {
		return f.count(`SELECT count(*) FROM swipes WHERE swiper_entity_id = ? AND swiped_entity_id = ?`, alice.EntityID, bob.EntityID)
	}

	if err := f.svc.Unlike(ctx, mallory.ID, alice.EntityID, bob.EntityID); !errors.Is(err, ErrNotEntityOwner) {
		t.Fatalf("withdrawing someone else's like: err = %v, want ErrNotEntityOwner", err)
	}
	if likes() != 1 {
		t.Fatal("alice's like was removed by someone else")
	}

	if err := f.svc.Unlike(ctx, alice.ID, alice.EntityID, bob.EntityID); err != nil {
		t.Fatalf("alice withdrawing her own like: %v", err)
	}
	if likes() != 0 {
		t.Fatal("the like is still there")
	}
}

func TestRewindSwipe(t *testing.T) {
	ctx := context.Background()
	swipes := func(f *swipeFixture, from, to uuid.UUID) int64 {
		return f.count(`SELECT count(*) FROM swipes WHERE swiper_entity_id = ? AND swiped_entity_id = ?`, from, to)
	}

	t.Run("only for plans with rewind", func(t *testing.T) {
		f := newSwipeFixture(t)
		alice, bob := f.user("alice"), f.user("bob")
		if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionPass); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.RewindSwipe(ctx, alice.ID, alice.EntityID, bob.EntityID); !errors.Is(err, ErrRewindNotInPlan) {
			t.Fatalf("err = %v, want ErrRewindNotInPlan", err)
		}
		if swipes(f, alice.EntityID, bob.EntityID) != 1 {
			t.Fatal("the pass was removed without the feature")
		}
	})

	t.Run("a pass is taken back", func(t *testing.T) {
		f := newSwipeFixture(t)
		alice, bob := f.user("alice"), f.user("bob")
		f.subs.rewind[alice.ID] = true
		if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionPass); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.RewindSwipe(ctx, alice.ID, alice.EntityID, bob.EntityID); err != nil {
			t.Fatal(err)
		}
		if swipes(f, alice.EntityID, bob.EntityID) != 0 {
			t.Fatal("the pass is still there")
		}
		// Seen again, the card can be liked.
		if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("likes and crushes cannot be rewound", func(t *testing.T) {
		f := newSwipeFixture(t)
		alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
		f.subs.rewind[alice.ID] = true
		f.subs.crushes[alice.ID] = 1
		if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.RewindSwipe(ctx, alice.ID, alice.EntityID, bob.EntityID); !errors.Is(err, ErrRewindOnlyPass) {
			t.Fatalf("rewinding a like: err = %v, want ErrRewindOnlyPass", err)
		}
		if _, err := f.swipe(alice, alice.EntityID, carol.EntityID, entities.SwipeDirectionCrush); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.RewindSwipe(ctx, alice.ID, alice.EntityID, carol.EntityID); !errors.Is(err, ErrRewindOnlyPass) {
			t.Fatalf("rewinding a crush: err = %v, want ErrRewindOnlyPass", err)
		}
		if swipes(f, alice.EntityID, bob.EntityID) != 1 || swipes(f, alice.EntityID, carol.EntityID) != 1 {
			t.Fatal("a like or a crush was removed")
		}
	})

	t.Run("rewinding a pass brings back the like it cleared", func(t *testing.T) {
		f := newSwipeFixture(t)
		alice, bob := f.user("alice"), f.user("bob")
		f.subs.rewind[bob.ID] = true
		if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatal(err)
		}
		var liked time.Time
		f.db.Raw(`SELECT created_at FROM swipes WHERE swiper_entity_id = ? AND swiped_entity_id = ?`, alice.EntityID, bob.EntityID).Scan(&liked)

		// Bob passes on her by mistake: her like is cleared...
		if _, err := f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionPass); err != nil {
			t.Fatal(err)
		}
		if swipes(f, alice.EntityID, bob.EntityID) != 0 {
			t.Fatal("the pass did not clear alice's like")
		}
		// ...and comes back, as it was, when he rewinds.
		if err := f.svc.RewindSwipe(ctx, bob.ID, bob.EntityID, alice.EntityID); err != nil {
			t.Fatal(err)
		}
		var restored struct {
			Direction string
			CreatedAt time.Time
		}
		f.db.Raw(`SELECT direction, created_at FROM swipes WHERE swiper_entity_id = ? AND swiped_entity_id = ?`, alice.EntityID, bob.EntityID).Scan(&restored)
		if restored.Direction != string(entities.SwipeDirectionLike) || !restored.CreatedAt.Equal(liked) {
			t.Fatalf("restored like = %+v, want LIKE from %v", restored, liked)
		}
		// Now he likes her: it is a match.
		match, err := f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionLike)
		if err != nil || match == nil {
			t.Fatalf("like after the rewind: match %v err %v, want a match", match, err)
		}
	})

	t.Run("only the last swipe, back step by step", func(t *testing.T) {
		f := newSwipeFixture(t)
		alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
		f.subs.rewind[alice.ID] = true
		if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionPass); err != nil {
			t.Fatal(err)
		}
		if _, err := f.swipe(alice, alice.EntityID, carol.EntityID, entities.SwipeDirectionPass); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.RewindSwipe(ctx, alice.ID, alice.EntityID, bob.EntityID); !errors.Is(err, ErrNothingToRewind) {
			t.Fatalf("rewinding an older swipe: err = %v, want ErrNothingToRewind", err)
		}
		if err := f.svc.RewindSwipe(ctx, alice.ID, alice.EntityID, uuid.New()); !errors.Is(err, ErrNothingToRewind) {
			t.Fatalf("rewinding a swipe that does not exist: err = %v", err)
		}
		if err := f.svc.RewindSwipe(ctx, alice.ID, alice.EntityID, carol.EntityID); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.RewindSwipe(ctx, alice.ID, alice.EntityID, bob.EntityID); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("a like after a pass blocks rewinding it", func(t *testing.T) {
		f := newSwipeFixture(t)
		alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
		f.subs.rewind[alice.ID] = true
		if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionPass); err != nil {
			t.Fatal(err)
		}
		if _, err := f.swipe(alice, alice.EntityID, carol.EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.RewindSwipe(ctx, alice.ID, alice.EntityID, bob.EntityID); !errors.Is(err, ErrNothingToRewind) {
			t.Fatalf("err = %v, want ErrNothingToRewind", err)
		}
	})

	t.Run("only as your own entity", func(t *testing.T) {
		f := newSwipeFixture(t)
		alice, bob, mallory := f.user("alice"), f.user("bob"), f.user("mallory")
		f.subs.rewind[mallory.ID] = true
		if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionPass); err != nil {
			t.Fatal(err)
		}
		if err := f.svc.RewindSwipe(ctx, mallory.ID, alice.EntityID, bob.EntityID); !errors.Is(err, ErrNotEntityOwner) {
			t.Fatalf("err = %v, want ErrNotEntityOwner", err)
		}
	})
}

// A pass keeps the profile out of the deck for pass_recycle_minutes, then it
// can come back.
func TestPassKeepsAProfileOutOfTheDeck(t *testing.T) {
	f := newSwipeFixture(t)
	alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
	if seen := f.userCandidates(alice); !seen[bob.EntityID] || !seen[carol.EntityID] {
		t.Fatal("the setup is off: alice should see bob and carol")
	}

	if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionPass); err != nil {
		t.Fatal(err)
	}
	var stored string
	f.db.Raw(`SELECT direction FROM swipes WHERE swiper_entity_id = ? AND swiped_entity_id = ?`, alice.EntityID, bob.EntityID).Scan(&stored)
	if stored != "PASS" {
		t.Fatalf("stored direction = %q, want PASS", stored)
	}
	if seen := f.userCandidates(alice); seen[bob.EntityID] || !seen[carol.EntityID] {
		t.Fatalf("right after passing: bob shown = %v (want false), carol = %v", seen[bob.EntityID], seen[carol.EntityID])
	}

	// After the recycle window (4320 minutes by default) bob can come back.
	f.db.Exec(`UPDATE swipes SET updated_at = NOW() - INTERVAL '4321 minutes' WHERE swiper_entity_id = ? AND swiped_entity_id = ?`, alice.EntityID, bob.EntityID)
	if !f.userCandidates(alice)[bob.EntityID] {
		t.Fatal("bob did not come back after the recycle window")
	}
}

func TestRankingComesFromTheConfigs(t *testing.T) {
	svc := &swipeService{config: newTestConfig(map[string]string{
		"premium_score": "75", "boost_score": "300.5", "score_weight": "0.9", "random_weight": "0.1",
	})}
	swiper := uuid.New()
	got := svc.withRanking("p={{premium_score}} b={{boost_score}} s={{score_weight}} r={{random_weight}} c={{crush_score_bonus}} w={{swiper_entity}}", swiper)
	if got != "p=75 b=300.5 s=0.9 r=0.1 c=500 w="+swiper.String() {
		t.Fatalf("got %q", got)
	}
	// The seeded values.
	svc = &swipeService{config: newTestConfig(nil)}
	if got := svc.withRanking("{{premium_score}} {{boost_score}} {{score_weight}} {{random_weight}}", swiper); got != "50 200 0.7 0.3" {
		t.Fatalf("defaults: %q", got)
	}
}

// likeNotices records the like notices and when they are due.
type likeNotices struct {
	NotificationService
	after map[uuid.UUID]time.Duration // by target entity
}

func (n *likeNotices) TriggerLikeNotification(_ context.Context, _, target uuid.UUID, _ bool, after time.Duration) error {
	n.after[target] = after
	return nil
}

func (n *likeNotices) TriggerMatchNotification(context.Context, uuid.UUID, uuid.UUID, uuid.UUID) error {
	return nil
}

func TestIncomingLikesAreHeldBack(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	notices := &likeNotices{after: map[uuid.UUID]time.Duration{}}
	f.svc.(*swipeService).notify = notices
	free, premium, alice, bob := f.user("free"), f.user("premium"), f.user("alice"), f.user("bob")
	f.subscribeUntil(premium, time.Now().Add(time.Hour))
	f.subs.crushes[bob.ID] = 1

	if _, err := f.swipe(alice, alice.EntityID, free.EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatal(err)
	}
	if notices.after[free.EntityID] != 60*time.Minute {
		t.Fatalf("free target notified after %v, want 60m", notices.after[free.EntityID])
	}
	if _, err := f.swipe(alice, alice.EntityID, premium.EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatal(err)
	}
	if _, err := f.swipe(bob, bob.EntityID, free.EntityID, entities.SwipeDirectionCrush); err != nil {
		t.Fatal(err)
	}

	// Notices are due when the like shows; a crush at once.
	if notices.after[premium.EntityID] != 10*time.Minute {
		t.Fatalf("premium target notified after %v, want 10m", notices.after[premium.EntityID])
	}
	if notices.after[free.EntityID] != 0 {
		t.Fatalf("the crush to the free user was held back %v", notices.after[free.EntityID])
	}

	likers := func(u *entities.User) map[uuid.UUID]bool {
		f.subs.seeLikes[u.ID] = true // who liked them, to tell the likes apart
		got, err := f.svc.GetIncomingLikes(ctx, u.ID, 50, 0)
		if err != nil {
			t.Fatal(err)
		}
		out := map[uuid.UUID]bool{}
		for _, l := range got {
			out[l.Entity.ID] = true
		}
		return out
	}
	count := func(u *entities.User) int {
		s, err := f.svc.GetLikesSummary(ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		return s.Count
	}

	// Right away: the crush shows, the likes do not.
	if l := likers(free); !l[bob.EntityID] || l[alice.EntityID] || count(free) != 1 {
		t.Fatalf("free user right away: bob (crush) %v, alice (like) %v, count %d; want only the crush", l[bob.EntityID], l[alice.EntityID], count(free))
	}
	if likers(premium)[alice.EntityID] || count(premium) != 0 {
		t.Fatal("the premium user sees a like before 10 minutes")
	}

	age := func(target *entities.User, minutes int) {
		f.db.Exec(`UPDATE swipes SET updated_at = NOW() - make_interval(mins => ?), created_at = NOW() - make_interval(mins => ?)
			WHERE swiper_entity_id = ? AND swiped_entity_id = ?`, minutes, minutes, alice.EntityID, target.EntityID)
	}
	// 11 minutes: the premium user sees it, the free user not yet.
	age(premium, 11)
	age(free, 11)
	if !likers(premium)[alice.EntityID] || count(premium) != 1 {
		t.Fatal("the premium user does not see a like after 11 minutes")
	}
	if likers(free)[alice.EntityID] {
		t.Fatal("the free user sees a like after 11 minutes")
	}
	// 61 minutes: the free user sees it too.
	age(free, 61)
	if !likers(free)[alice.EntityID] || count(free) != 2 {
		t.Fatalf("the free user after an hour: alice %v, count %d", likers(free)[alice.EntityID], count(free))
	}
}

func TestCrushRaisesTheSenderInTheDeck(t *testing.T) {
	f := newSwipeFixture(t)
	// No chance in the order: only the score decides.
	f.svc.(*swipeService).config = newTestConfig(map[string]string{"random_weight": "0", "score_weight": "1"})
	alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
	// Carol was active more recently, so she would come first...
	f.db.Model(&entities.User{}).Where("id = ?", bob.ID).Update("last_active_at", time.Now().Add(-5*time.Hour))
	f.subs.crushes[bob.ID] = 1
	order := func() []uuid.UUID {
		f.db.Exec("DELETE FROM entity_impressions")
		got, err := f.svc.GetSwipeUserCandidates(context.Background(), alice.ID, SwipeFilter{SwiperEntityID: alice.EntityID}, 1_000_000)
		if err != nil {
			t.Fatal(err)
		}
		var ids []uuid.UUID
		for _, c := range got {
			if c.Entity.ID == bob.EntityID || c.Entity.ID == carol.EntityID {
				ids = append(ids, c.Entity.ID)
			}
		}
		return ids
	}
	if got := order(); len(got) != 2 || got[0] != carol.EntityID {
		t.Fatalf("before the crush: %v, want carol first", got)
	}
	// ...until bob sends alice a crush.
	if _, err := f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionCrush); err != nil {
		t.Fatal(err)
	}
	// Swiping made bob active now; put that back so only the crush differs.
	f.db.Model(&entities.User{}).Where("id = ?", bob.ID).Update("last_active_at", time.Now().Add(-5*time.Hour))
	if got := order(); len(got) != 2 || got[0] != bob.EntityID {
		t.Fatalf("after the crush: %v, want bob first", got)
	}
}

func TestLikeLimit(t *testing.T) {
	f := newSwipeFixture(t)
	// 2 likes per hour.
	f.svc.(*swipeService).config = newTestConfig(map[string]string{"max_limit_likes_free": "2", "like_limit_window_minutes": "60"})
	alice := f.user("alice")
	others := []*entities.User{f.user("b"), f.user("c"), f.user("d"), f.user("e")}

	for _, o := range others[:2] {
		if _, err := f.swipe(alice, alice.EntityID, o.EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := f.swipe(alice, alice.EntityID, others[2].EntityID, entities.SwipeDirectionLike); !errors.Is(err, ErrLikeLimitReached) {
		t.Fatalf("third like: err = %v, want ErrLikeLimitReached", err)
	}
	// Passes are not limited, crushes do not count, and liking again someone
	// already liked is not a new like.
	if _, err := f.swipe(alice, alice.EntityID, others[2].EntityID, entities.SwipeDirectionPass); err != nil {
		t.Fatalf("a pass over the like limit: %v", err)
	}
	f.subs.crushes[alice.ID] = 1
	if _, err := f.swipe(alice, alice.EntityID, others[3].EntityID, entities.SwipeDirectionCrush); err != nil {
		t.Fatalf("a crush over the like limit: %v", err)
	}
	if _, err := f.swipe(alice, alice.EntityID, others[0].EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatalf("liking the same person again: %v", err)
	}

	// Many passes in a row are fine.
	for i := 0; i < 5; i++ {
		if _, err := f.swipe(alice, alice.EntityID, f.user("passed").EntityID, entities.SwipeDirectionPass); err != nil {
			t.Fatalf("pass %d: %v", i+1, err)
		}
	}

	// The window rolls: likes older than an hour no longer count.
	f.db.Exec(`UPDATE swipes SET updated_at = NOW() - INTERVAL '61 minutes' WHERE swiper_entity_id = ? AND direction = 'LIKE'`, alice.EntityID)
	if _, err := f.swipe(alice, alice.EntityID, others[2].EntityID, entities.SwipeDirectionLike); err != nil {
		t.Fatalf("a like an hour later: %v", err)
	}

	// A plan with unlimited likes is not limited.
	bob := f.user("bob")
	f.subs.unlimited = map[uuid.UUID]bool{bob.ID: true}
	for _, o := range others {
		if _, err := f.swipe(bob, bob.EntityID, o.EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatalf("unlimited likes: %v", err)
		}
	}
}

// subscribeUntil gives u a subscription running until the given time (in
// the past: one that has ended).
func (f *swipeFixture) subscribeUntil(u *entities.User, until time.Time) {
	f.t.Helper()
	plan := entities.SubscriptionPlan{Name: "plan-" + uuid.NewString()[:8], IsActive: true, Rank: 1}
	if err := f.db.Create(&plan).Error; err != nil {
		f.t.Fatal(err)
	}
	sub := entities.UserSubscription{UserID: u.ID, PlanID: plan.ID, StartedAt: until.Add(-30 * 24 * time.Hour), ExpiredAt: until, IsActive: true, Source: entities.SubscriptionAdmin}
	if err := f.db.Create(&sub).Error; err != nil {
		f.t.Fatal(err)
	}
}

// Premium is a running subscription: it ends with the subscription, with
// nothing to switch off.
func TestPremiumEndsWithTheSubscription(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	svc := f.svc.(*swipeService)
	running, ended, never := f.user("running"), f.user("ended"), f.user("never")
	f.subscribeUntil(running, time.Now().Add(24*time.Hour))
	f.subscribeUntil(ended, time.Now().Add(-time.Minute))

	premiumDelay, freeDelay := svc.config.Int("incoming_like_delay_premium"), svc.config.Int("incoming_like_delay_free")
	if premiumDelay == freeDelay {
		t.Fatal("the test configs give premium and free the same delay; the test proves nothing")
	}
	for u, want := range map[*entities.User]int{running: premiumDelay, ended: freeDelay, never: freeDelay} {
		if got := svc.likeDelayMinutes(ctx, u.ID); got != want {
			t.Errorf("%s: like delay %d, want %d", u.FullName, got, want)
		}
	}
}

// fakePreviews stands in for MediaService: a preview names its media.
type fakePreviews struct{}

func (fakePreviews) BlurredPreview(_ context.Context, m *entities.Media) (string, error) {
	return "blurred:" + m.ID.String(), nil
}

// photo gives u a main profile photo.
func (f *swipeFixture) photo(u *entities.User) *entities.Media {
	f.t.Helper()
	m := &entities.Media{OwnerID: &u.ID, Purpose: entities.MediaPurposeProfilePhoto, Kind: entities.MediaKindImage,
		Visibility: entities.MediaVisibilityPublic, Status: entities.MediaStatusReady, Storage: "test", ObjectKey: "public/" + uuid.NewString()}
	m.ID = uuid.New()
	if err := f.db.Create(m).Error; err != nil {
		f.t.Fatal(err)
	}
	p := &entities.Photo{UserID: u.ID, MediaID: m.ID, IsMain: true}
	p.ID = uuid.New()
	if err := f.db.Create(p).Error; err != nil {
		f.t.Fatal(err)
	}
	return m
}

// Without see_likes, who liked you stays on the server: each like comes with
// no entity, user or group, only blurred photos (a user's, or a group's
// members'). With it, the likes say who sent them.
func TestLikesWithoutSeeLikesAreLocked(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	target := f.user("Target")
	alice, bob, cara := f.user("Alice"), f.user("Bob"), f.user("Cara")
	alicePhoto, bobPhoto, caraPhoto := f.photo(alice), f.photo(bob), f.photo(cara)
	pair := f.group("Pair", bob, cara)

	// Crushes show at once (likes wait a while).
	f.subs.crushes[alice.ID] = 1
	if _, err := f.swipe(alice, alice.EntityID, target.EntityID, entities.SwipeDirectionCrush); err != nil {
		t.Fatal(err)
	}
	f.subs.crushes[bob.ID] = 1
	if _, err := f.swipe(bob, pair.EntityID, target.EntityID, entities.SwipeDirectionCrush); err != nil {
		t.Fatal(err)
	}

	likes, err := f.svc.GetIncomingLikes(ctx, target.ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(likes) != 2 {
		t.Fatalf("got %d likes, want 2", len(likes))
	}
	previews := map[string]bool{}
	for _, l := range likes {
		if !l.Locked || l.Entity.ID != uuid.Nil || l.User != nil || l.Group != nil {
			t.Fatalf("a like without see_likes says who sent it: %+v", l)
		}
		if !l.IsCrush {
			t.Fatal("a locked like lost that it is a crush")
		}
		for _, p := range l.BlurredPhotos {
			previews[p] = true
		}
	}
	for _, m := range []*entities.Media{alicePhoto, bobPhoto, caraPhoto} {
		if !previews["blurred:"+m.ID.String()] {
			t.Fatalf("no blurred photo for media %s among %v", m.ID, previews)
		}
	}

	summary, err := f.svc.GetLikesSummary(ctx, target.ID)
	if err != nil {
		t.Fatal(err)
	}
	if summary.LastPhotoPreview != "" && !strings.HasPrefix(summary.LastPhotoPreview, "blurred:") {
		t.Fatalf("the summary shows a photo that is not blurred: %q", summary.LastPhotoPreview)
	}

	f.subs.seeLikes[target.ID] = true
	likes, err = f.svc.GetIncomingLikes(ctx, target.ID, 20, 0)
	if err != nil {
		t.Fatal(err)
	}
	from := map[uuid.UUID]bool{}
	for _, l := range likes {
		if l.Locked || len(l.BlurredPhotos) > 0 {
			t.Fatalf("a like with see_likes is locked: %+v", l)
		}
		from[l.Entity.ID] = true
	}
	if !from[alice.EntityID] || !from[pair.EntityID] {
		t.Fatalf("with see_likes the likes come from %v, want Alice and Pair", from)
	}
}

// Pages of likes split the list the same way every time: together they hold
// every like once, newest first, each with its own ID.
func TestIncomingLikesComeInPages(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	target := f.user("Target")
	f.subs.seeLikes[target.ID] = true
	// Same second for all: the order must not depend on the clock alone.
	for i := 0; i < 5; i++ {
		liker := f.user(fmt.Sprintf("Liker%d", i))
		f.subs.crushes[liker.ID] = 1
		if _, err := f.swipe(liker, liker.EntityID, target.EntityID, entities.SwipeDirectionCrush); err != nil {
			t.Fatal(err)
		}
	}
	f.db.Exec(`UPDATE swipes SET updated_at = date_trunc('second', NOW()) WHERE swiped_entity_id = ?`, target.EntityID)

	seen := map[uuid.UUID]bool{}
	for offset := 0; offset < 6; offset += 2 {
		got, err := f.svc.GetIncomingLikes(ctx, target.ID, 2, offset)
		if err != nil {
			t.Fatal(err)
		}
		want := min(2, 5-offset)
		if len(got) != want {
			t.Fatalf("page at %d has %d likes, want %d", offset, len(got), want)
		}
		for _, l := range got {
			if l.SwipeID == uuid.Nil || seen[l.SwipeID] {
				t.Fatalf("like %s missing an ID or on two pages", l.SwipeID)
			}
			seen[l.SwipeID] = true
		}
	}
	if len(seen) != 5 {
		t.Fatalf("pages held %d likes, want all 5", len(seen))
	}
}
