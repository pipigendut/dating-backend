package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// Jakarta and Bandung are about 120 km apart.
const (
	jakartaLat, jakartaLng = -6.2000, 106.8167
	bandungLat, bandungLng = -6.9175, 107.6191
)

// placeAt sets a user's location.
func (f *swipeFixture) placeAt(u *entities.User, lat, lng float64) {
	f.t.Helper()
	if err := f.db.Model(&entities.User{}).Where("id = ?", u.ID).
		Updates(map[string]any{"latitude": lat, "longitude": lng}).Error; err != nil {
		f.t.Fatal(err)
	}
	u.Latitude, u.Longitude = &lat, &lng
}

// candidateOrder returns the entity IDs u is shown for filter, in order.
func (f *swipeFixture) candidatesFor(u *entities.User, filter SwipeFilter) []uuid.UUID {
	f.t.Helper()
	f.db.Exec("DELETE FROM entity_impressions")
	filter.SwiperEntityID = u.EntityID
	got, err := f.svc.GetSwipeUserCandidates(context.Background(), u.ID, filter, 1_000_000)
	if err != nil {
		f.t.Fatalf("candidates: %v", err)
	}
	ids := make([]uuid.UUID, 0, len(got))
	for _, c := range got {
		ids = append(ids, c.Entity.ID)
	}
	return ids
}

func indexOf(ids []uuid.UUID, id uuid.UUID) int {
	for i, x := range ids {
		if x == id {
			return i
		}
	}
	return -1
}

func TestCandidatesDistance(t *testing.T) {
	f := newSwipeFixture(t)
	alice := f.user("alice")
	f.placeAt(alice, jakartaLat, jakartaLng)
	near := f.user("near")
	f.placeAt(near, jakartaLat+0.05, jakartaLng) // ~6 km
	far := f.user("far")
	f.placeAt(far, bandungLat, bandungLng) // ~120 km
	km := 50

	t.Run("strict keeps only candidates within the distance", func(t *testing.T) {
		got := f.candidatesFor(alice, SwipeFilter{Distance: &km, StrictDistance: true})
		if indexOf(got, near.EntityID) < 0 {
			t.Fatal("a candidate within the distance is missing")
		}
		if indexOf(got, far.EntityID) >= 0 {
			t.Fatal("a candidate beyond the distance was shown")
		}
	})

	t.Run("not strict shows the ones beyond it after the ones within it", func(t *testing.T) {
		got := f.candidatesFor(alice, SwipeFilter{Distance: &km})
		n, fa := indexOf(got, near.EntityID), indexOf(got, far.EntityID)
		if n < 0 || fa < 0 {
			t.Fatalf("near at %d, far at %d: both should be shown", n, fa)
		}
		if n > fa {
			t.Fatalf("near at %d came after far at %d", n, fa)
		}
	})
}

func TestCandidatesSearchCenterNeedsPassport(t *testing.T) {
	f := newSwipeFixture(t)
	alice := f.user("alice")
	f.placeAt(alice, jakartaLat, jakartaLng)
	near := f.user("near")
	f.placeAt(near, jakartaLat+0.05, jakartaLng)
	far := f.user("far")
	f.placeAt(far, bandungLat, bandungLng)
	km := 50
	lat, lng := bandungLat, bandungLng
	inBandung := SwipeFilter{Distance: &km, StrictDistance: true, Latitude: &lat, Longitude: &lng}

	t.Run("without passport_mode the user's own location is used", func(t *testing.T) {
		got := f.candidatesFor(alice, inBandung)
		if indexOf(got, near.EntityID) < 0 || indexOf(got, far.EntityID) >= 0 {
			t.Fatal("the location in the filter was used without passport_mode")
		}
	})

	t.Run("with passport_mode the filter's location is used", func(t *testing.T) {
		f.subs.passport[alice.ID] = true
		got := f.candidatesFor(alice, inBandung)
		if indexOf(got, far.EntityID) < 0 || indexOf(got, near.EntityID) >= 0 {
			t.Fatal("the location in the filter was not used with passport_mode")
		}
	})
}

// The age filter works from the date of birth: whole years on today's date.
func TestCandidatesAge(t *testing.T) {
	f := newSwipeFixture(t)
	alice := f.user("alice")
	born := func(u *entities.User, years int, days int) {
		t.Helper()
		today := time.Now()
		dob := time.Date(today.Year()-years, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC).AddDate(0, 0, days)
		if err := f.db.Model(&entities.User{}).Where("id = ?", u.ID).Update("date_of_birth", dob).Error; err != nil {
			t.Fatal(err)
		}
	}
	turns25Today, turns25Tomorrow, is30, turns31Today := f.user("a"), f.user("b"), f.user("c"), f.user("d")
	born(turns25Today, 25, 0)
	born(turns25Tomorrow, 25, 1)
	born(is30, 30, -100)
	born(turns31Today, 31, 0)

	min, max := 25, 30
	got := f.candidatesFor(alice, SwipeFilter{MinAge: &min, MaxAge: &max})
	for u, want := range map[*entities.User]bool{turns25Today: true, turns25Tomorrow: false, is30: true, turns31Today: false} {
		if shown := indexOf(got, u.EntityID) >= 0; shown != want {
			t.Errorf("%s shown %v, want %v", u.FullName, shown, want)
		}
	}
}
