package mapper

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	dtov1 "github.com/pipigendut/dating-backend/internal/delivery/http/dto/mobile/v1"
	"github.com/pipigendut/dating-backend/internal/entities"
)

// privateKeys are what nobody but the user themselves may see.
var privateKeys = []string{
	"email", "date_of_birth", "latitude", "longitude", "phone", "password_hash",
	"subscription", "consumables", "interested_genders", "status", "verified_at",
	"created_at", "updated_at", "last_active_at", "devices", "auth_providers",
}

func fullUser() *entities.User {
	email := "ayu@example.test"
	lat, lng := -6.2, 106.8166
	verified := time.Now()
	gender := uuid.New()
	u := &entities.User{
		Email: &email, FullName: "Ayu", Bio: "hi", HeightCM: 160, Status: entities.UserStatusActive,
		DateOfBirth: time.Date(1995, 1, 1, 0, 0, 0, 0, time.UTC), LocationCity: "Jakarta", LocationCountry: "Indonesia",
		Latitude: &lat, Longitude: &lng, VerifiedAt: &verified, GenderID: &gender, LastActiveAt: time.Now(),
		InterestedGenders: []entities.MasterGender{{Name: "Men"}},
		Subscriptions:     []entities.UserSubscription{{PlanID: uuid.New(), IsActive: true}},
		Consumables:       []entities.UserConsumable{{ItemType: "crush", Amount: 3}},
		Photos:            []entities.Photo{{IsMain: true}},
	}
	u.ID, u.EntityID = uuid.New(), uuid.New()
	return u
}

func jsonKeys(t *testing.T, v any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]any{}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The public profile type cannot even carry a private field.
func TestPublicProfileHasNoPrivateField(t *testing.T) {
	typ := reflect.TypeOf(dtov1.PublicProfileResponse{})
	for i := range typ.NumField() {
		name := strings.Split(typ.Field(i).Tag.Get("json"), ",")[0]
		for _, private := range privateKeys {
			if name == private {
				t.Errorf("PublicProfileResponse has the private field %q", name)
			}
		}
	}
}

func TestPublicProfileJSONLeavesOutPrivateData(t *testing.T) {
	lat, lng := -6.3, 106.8166
	viewer := Viewer{Latitude: &lat, Longitude: &lng}
	got := jsonKeys(t, ToPublicProfileResponse(fullUser(), viewer, nil))
	for _, private := range privateKeys {
		if _, ok := got[private]; ok {
			t.Errorf("a public profile has %q: %v", private, got[private])
		}
	}
	for _, public := range []string{"id", "entity_id", "full_name", "age", "bio", "gender", "location_city", "is_verified", "distance_km", "photos"} {
		if _, ok := got[public]; !ok {
			t.Errorf("a public profile lacks %q", public)
		}
	}
	if got["is_verified"] != true {
		t.Errorf("is_verified = %v", got["is_verified"])
	}
	// 0.1 degree of latitude is about 11 km.
	if got["distance_km"] != float64(11) {
		t.Errorf("distance_km = %v, want 11", got["distance_km"])
	}

	lite := jsonKeys(t, ToPublicProfileLiteResponse(fullUser(), viewer, nil))
	for _, private := range privateKeys {
		if _, ok := lite[private]; ok {
			t.Errorf("a lite public profile has %q", private)
		}
	}

	group := &entities.Group{Name: "g", Members: []entities.GroupMember{{User: fullUser()}}}
	members := jsonKeys(t, ToGroupResponse(group, viewer, nil))["members"].([]any)
	for _, private := range privateKeys {
		if _, ok := members[0].(map[string]any)[private]; ok {
			t.Errorf("a group member has %q", private)
		}
	}
}

func TestPublicProfileAgeAndDistance(t *testing.T) {
	u := fullUser()
	today := time.Now()
	u.DateOfBirth = time.Date(today.Year()-30, today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	if got := ToPublicProfileResponse(u, Viewer{}, nil); got.Age != 30 || got.DistanceKm != nil {
		t.Fatalf("age %d distance %v; want 30 and no distance without the viewer's location", got.Age, got.DistanceKm)
	}
	u.Latitude = nil
	lat, lng := -6.2, 106.8166
	if got := ToPublicProfileResponse(u, Viewer{Latitude: &lat, Longitude: &lng}, nil); got.DistanceKm != nil {
		t.Fatalf("distance %v without their location", *got.DistanceKm)
	}
	same := fullUser()
	if got := ToPublicProfileResponse(same, Viewer{Latitude: same.Latitude, Longitude: same.Longitude}, nil); got.DistanceKm == nil || *got.DistanceKm != 0 {
		t.Fatalf("distance to the same place = %v", got.DistanceKm)
	}
}

// The user's own profile keeps what they need to edit it.
func TestOwnProfileKeepsPrivateData(t *testing.T) {
	got := jsonKeys(t, ToOwnProfileResponse(fullUser(), nil))
	for _, key := range []string{"email", "date_of_birth", "latitude", "longitude", "subscription", "consumables", "interested_genders"} {
		if _, ok := got[key]; !ok {
			t.Errorf("the own profile lacks %q", key)
		}
	}
}

// Lists are never left out or null: an empty one is [].
func TestEmptyListsAreSentEmpty(t *testing.T) {
	u := &entities.User{FullName: "Empty"}
	for name, keys := range map[string]map[string]any{
		"full":  jsonKeys(t, ToPublicProfileResponse(u, Viewer{}, nil)),
		"short": jsonKeys(t, ToPublicProfileLiteResponse(u, Viewer{}, nil)),
		"group": jsonKeys(t, ToGroupResponse(&entities.Group{Name: "Nobody"}, Viewer{}, nil)),
	} {
		lists := []string{"interests", "languages", "photos"}
		if name == "group" {
			lists = []string{"members", "main_photos"}
		}
		for _, key := range lists {
			if v, ok := keys[key].([]any); !ok || len(v) != 0 {
				t.Errorf("%s %s = %#v, want []", name, key, keys[key])
			}
		}
	}
}
