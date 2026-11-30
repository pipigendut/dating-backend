package services

import (
	"errors"
	"regexp"
	"testing"
	"time"

	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/username"
)

// The username an account gets, and when it follows the name.
func TestUsernameIsMadeFromTheName(t *testing.T) {
	f := newSwipeFixture(t)
	users := NewUserService(impl.NewUserRepo(f.db), impl.NewJobRepository(f.db), nil, nil, nil, nil)

	named := f.user("Rina Putri")
	if !regexp.MustCompile(`^rina[0-9]{4}$`).MatchString(named.Username) {
		t.Fatalf("a new account named Rina got %q", named.Username)
	}

	// An email sign-up has no name yet: a placeholder, replaced once
	// onboarding saves the name.
	unnamed := f.user("")
	if !regexp.MustCompile(`^user[0-9]{4}$`).MatchString(unnamed.Username) {
		t.Fatalf("an account without a name got %q", unnamed.Username)
	}
	if err := users.UpdateProfile(unnamed.ID, UpdateProfileRequest{FullName: ptr("Budi Santoso")}); err != nil {
		t.Fatal(err)
	}
	budi := f.reload(unnamed)
	if !regexp.MustCompile(`^budi[0-9]{4}$`).MatchString(budi.Username) || budi.UsernameChangedAt != nil {
		t.Fatalf("after onboarding: %q (changed at %v), want budi + digits, made for them", budi.Username, budi.UsernameChangedAt)
	}

	// Renaming later keeps the username: it may have been shared.
	if err := users.UpdateProfile(budi.ID, UpdateProfileRequest{FullName: ptr("Bambang")}); err != nil {
		t.Fatal(err)
	}
	if got := f.reload(budi).Username; got != budi.Username {
		t.Fatalf("a rename changed the username from %q to %q", budi.Username, got)
	}
}

// Choosing a username: normalized, checked, unique, once every 30 days; and
// a deleted account's is free again.
func TestChoosingAUsername(t *testing.T) {
	f := newSwipeFixture(t)
	users := NewUserService(impl.NewUserRepo(f.db), impl.NewJobRepository(f.db), nil, nil, nil, nil)
	rina, sari := f.user("Rina"), f.user("Sari")

	if err := users.UpdateProfile(rina.ID, UpdateProfileRequest{Username: ptr(" @Rina.Putri ")}); err != nil {
		t.Fatal(err)
	}
	got := f.reload(rina)
	if got.Username != "rina.putri" || got.UsernameChangedAt == nil {
		t.Fatalf("chose @Rina.Putri, stored %q (changed at %v)", got.Username, got.UsernameChangedAt)
	}

	if err := users.UpdateProfile(sari.ID, UpdateProfileRequest{Username: ptr("RINA.PUTRI")}); !errors.Is(err, ErrUsernameTaken) {
		t.Fatalf("taking Rina's username: %v, want taken", err)
	}
	if err := users.UpdateProfile(sari.ID, UpdateProfileRequest{Username: ptr("_sari")}); !errors.Is(err, username.ErrInvalid) {
		t.Fatalf("an invalid username: %v", err)
	}
	// A refused username saves nothing else either.
	if err := users.UpdateProfile(sari.ID, UpdateProfileRequest{FullName: ptr("Sari W"), Username: ptr("x")}); err == nil {
		t.Fatal("an invalid username was accepted")
	}
	if f.reload(sari).FullName != "Sari" {
		t.Fatal("the rest of the profile saved with a refused username")
	}

	// Sending the same username again is no change.
	if err := users.UpdateProfile(rina.ID, UpdateProfileRequest{Username: ptr("rina.putri")}); err != nil {
		t.Fatalf("re-sending the same username: %v", err)
	}
	var tooSoon *UsernameTooSoonError
	if err := users.UpdateProfile(rina.ID, UpdateProfileRequest{Username: ptr("rina2")}); !errors.As(err, &tooSoon) {
		t.Fatalf("a second change at once: %v, want too soon", err)
	}
	if want := got.UsernameChangedAt.Add(username.ChangeEvery); !tooSoon.Next.Equal(want) {
		t.Fatalf("next change at %v, want %v", tooSoon.Next, want)
	}
	f.db.Model(&entities.User{}).Where("id = ?", rina.ID).Update("username_changed_at", time.Now().Add(-31*24*time.Hour))
	if err := users.UpdateProfile(rina.ID, UpdateProfileRequest{Username: ptr("rina2")}); err != nil {
		t.Fatalf("a change after 31 days: %v", err)
	}

	// Rina deletes her account: her username is free.
	if err := users.DeleteAccount(rina.ID); err != nil {
		t.Fatal(err)
	}
	if err := users.UpdateProfile(sari.ID, UpdateProfileRequest{Username: ptr("rina2")}); err != nil {
		t.Fatalf("taking a deleted account's username: %v", err)
	}
}

// reload reads u again from the database.
func (f *swipeFixture) reload(u *entities.User) *entities.User {
	f.t.Helper()
	var got entities.User
	if err := f.db.Unscoped().First(&got, "id = ?", u.ID).Error; err != nil {
		f.t.Fatal(err)
	}
	return &got
}
