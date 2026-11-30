package services

import (
	"context"
	"errors"
	"testing"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
)

// hideFromSwipe turns Show me in Swipe off the way a profile update does.
func (f *swipeFixture) hideFromSwipe(u *entities.User) {
	f.t.Helper()
	got, err := impl.NewUserRepo(f.db).GetWithRelations(u.ID)
	if err != nil {
		f.t.Fatal(err)
	}
	got.HiddenFromSwipe = true
	if err := impl.NewUserRepo(f.db).Update(got); err != nil {
		f.t.Fatal(err)
	}
	u.HiddenFromSwipe = true
}

func TestHiddenFromSwipe(t *testing.T) {
	ctx := context.Background()
	f := newSwipeFixture(t)
	alice, bob, carol := f.user("alice"), f.user("bob"), f.user("carol")
	if alice.HiddenFromSwipe {
		t.Fatal("a new account should be in Swipe")
	}
	f.hideFromSwipe(bob)

	t.Run("the setting is saved", func(t *testing.T) {
		if n := f.count(`SELECT count(*) FROM users WHERE id = ? AND hidden_from_swipe`, bob.ID); n != 1 {
			t.Fatal("hidden_from_swipe was not saved")
		}
	})

	t.Run("others don't see them", func(t *testing.T) {
		seen := f.userCandidates(alice)
		if seen[bob.EntityID] {
			t.Fatal("a hidden user was in the deck")
		}
		if !seen[carol.EntityID] {
			t.Fatal("a visible user is missing from the deck")
		}
	})

	t.Run("they don't get a deck", func(t *testing.T) {
		_, err := f.svc.GetSwipeUserCandidates(ctx, bob.ID, SwipeFilter{SwiperEntityID: bob.EntityID}, 10)
		if !errors.Is(err, ErrHiddenFromSwipe) {
			t.Fatalf("err = %v, want ErrHiddenFromSwipe", err)
		}
	})

	t.Run("they can't swipe", func(t *testing.T) {
		if _, err := f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionLike); !errors.Is(err, ErrHiddenFromSwipe) {
			t.Fatalf("err = %v, want ErrHiddenFromSwipe", err)
		}
	})

	t.Run("nobody can like them", func(t *testing.T) {
		if _, err := f.swipe(alice, alice.EntityID, bob.EntityID, entities.SwipeDirectionLike); !errors.Is(err, ErrEntityNotFound) {
			t.Fatalf("err = %v, want ErrEntityNotFound", err)
		}
	})

	t.Run("a group led by a hidden user is out of group decks", func(t *testing.T) {
		dave, erin := f.user("dave"), f.user("erin")
		mine := f.group("mine", alice, carol)
		theirs := f.group("theirs", bob, dave)
		open := f.group("open", erin, dave)
		f.db.Exec("DELETE FROM entity_impressions")
		got, err := f.svc.GetSwipeGroupCandidates(ctx, alice.ID, SwipeFilter{SwiperEntityID: mine.EntityID}, 1_000_000)
		if err != nil {
			t.Fatal(err)
		}
		seen := map[any]bool{}
		for _, c := range got {
			seen[c.Entity.ID] = true
		}
		if seen[theirs.EntityID] || seen[bob.EntityID] {
			t.Fatal("a hidden user or their group was in the group deck")
		}
		if !seen[open.EntityID] {
			t.Fatal("a group led by a visible user is missing")
		}
		if _, err := f.swipe(alice, mine.EntityID, theirs.EntityID, entities.SwipeDirectionLike); !errors.Is(err, ErrEntityNotFound) {
			t.Fatalf("liking the hidden user's group: err = %v, want ErrEntityNotFound", err)
		}
	})

	t.Run("turned back on, they are in again", func(t *testing.T) {
		if err := f.db.Model(&entities.User{}).Where("id = ?", bob.ID).Update("hidden_from_swipe", false).Error; err != nil {
			t.Fatal(err)
		}
		if !f.userCandidates(alice)[bob.EntityID] {
			t.Fatal("a user back in Swipe is missing from the deck")
		}
		if _, err := f.swipe(bob, bob.EntityID, alice.EntityID, entities.SwipeDirectionLike); err != nil {
			t.Fatalf("swiping after turning it back on: %v", err)
		}
	})
}

func TestSignUpForEventsOnly(t *testing.T) {
	f := newSessionFixture(t)
	hidden := func(email string) bool {
		var h bool
		if err := f.db.Raw(`SELECT hidden_from_swipe FROM users WHERE email = ?`, email).Scan(&h).Error; err != nil {
			t.Fatal(err)
		}
		return h
	}
	signUp := func(name string, show *bool) string {
		email := uniqueEmail(name)
		p := profile()
		p.ShowInSwipe = show
		reg := RegisterEmailDTO{Email: email, Password: "password123", EmailToken: emailToken(t, email), Profile: p, Device: phone(name)}
		if _, _, _, err := f.auth.RegisterEmail(reg); err != nil {
			t.Fatalf("sign-up %s: %v", name, err)
		}
		return email
	}
	no, yes := false, true

	if !hidden(signUp("events", &no)) {
		t.Fatal("an events-only sign-up is in Swipe")
	}
	if hidden(signUp("both", &yes)) {
		t.Fatal("a sign-up for Swipe is hidden")
	}
	if hidden(signUp("unsaid", nil)) {
		t.Fatal("a sign-up that doesn't say is hidden")
	}
}
