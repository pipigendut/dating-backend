package v1

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"github.com/pipigendut/dating-backend/internal/entities"
	"github.com/pipigendut/dating-backend/internal/infra/seeds"
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/services"
	"github.com/pipigendut/dating-backend/internal/testdb"
	"gorm.io/gorm"
)

// seedConfig answers the configs with their seeded values.
type seedConfig struct {
	services.ConfigService
	values map[string]string
}

func newSeedConfig() seedConfig {
	c := seedConfig{values: map[string]string{}}
	for _, cfg := range seeds.AppConfigs(false) {
		c.values[cfg.Key] = cfg.Value
	}
	return c
}

func (c seedConfig) decode(key string, v any)     { _ = json.Unmarshal([]byte(c.values[key]), v) }
func (c seedConfig) Int(key string) (v int)       { c.decode(key, &v); return }
func (c seedConfig) Float(key string) (v float64) { c.decode(key, &v); return }
func (c seedConfig) String(key string) (v string) { c.decode(key, &v); return }
func (c seedConfig) Bool(key string) (v bool)     { c.decode(key, &v); return }

type noURLs struct{}

func (noURLs) MediaURL(*entities.Media) string { return "" }

func privacyUser(t *testing.T, db *gorm.DB, name string, lat, lng float64) *entities.User {
	t.Helper()
	email := name + "-" + uuid.NewString()[:8] + "@example.test"
	u := &entities.User{Email: &email, FullName: name, Status: entities.UserStatusActive, LastActiveAt: time.Now(),
		DateOfBirth: time.Date(1995, 6, 15, 0, 0, 0, 0, time.UTC), Latitude: &lat, Longitude: &lng, LocationCity: "Jakarta"}
	u.ID = uuid.New()
	if err := impl.NewUserRepo(db).CreateWithRelations(u); err != nil {
		t.Fatal(err)
	}
	return u
}

var leakedKeys = []string{"email", "date_of_birth", "latitude", "longitude", "subscription", "consumables", "interested_genders"}

// Another user's profile, in the discovery feed and by id, has none of their
// private data; the user's own profile has all of theirs.
func TestOtherUsersPrivateDataStaysPrivate(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testdb.Open(t)
	userRepo, entityRepo := impl.NewUserRepo(db), impl.NewEntityRepository(db)

	// Shifted far from anyone other tests create, so the feed is just them.
	viewer := privacyUser(t, db, "viewer", 61.2, 25.0)
	other := privacyUser(t, db, "other", 61.3, 25.0)
	gone := privacyUser(t, db, "gone", 61.25, 25.0)

	users := services.NewUserService(userRepo, impl.NewJobRepository(db), nil, nil, nil, nil)
	if err := users.DeleteAccount(gone.ID); err != nil {
		t.Fatal(err)
	}
	swipes := services.NewSwipeService(db, newSeedConfig(), nil, nil, nil, impl.NewSwipeRepository(db), userRepo, entityRepo, impl.NewGroupRepository(db), nil)
	blocks := services.NewBlockService(impl.NewBlockRepository(db), entityRepo, nil)

	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("userID", viewer.ID) })
	userH := NewUserHandler(users, nil, nil, services.NewEntityService(entityRepo, userRepo), blocks)
	r.GET("/users/profile", userH.GetMyProfile)
	r.GET("/users/profile/:id", userH.GetProfile)
	r.GET("/swipe/candidates", NewSwipeHandler(swipes, noURLs{}, users).GetCandidates)

	get := func(path string) any {
		t.Helper()
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", path, w.Code, w.Body.String())
		}
		var body struct {
			Data any `json:"data"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		return body.Data
	}
	noLeak := func(where string, profile map[string]any) {
		t.Helper()
		for _, key := range leakedKeys {
			if v, ok := profile[key]; ok {
				t.Errorf("%s: another user's %s is sent: %v", where, key, v)
			}
		}
		// 0.1 degree of latitude: about 11 km.
		if profile["distance_km"] != float64(11) || profile["age"] == float64(0) {
			t.Errorf("%s: distance_km %v age %v; want 11 km and the age", where, profile["distance_km"], profile["age"])
		}
	}

	feed := get("/swipe/candidates?swiper_entity_id=" + viewer.EntityID.String())
	var found bool
	for _, item := range feed.([]any) {
		user, _ := item.(map[string]any)["user"].(map[string]any)
		switch user["id"] {
		case other.ID.String():
			found = true
			noLeak("the discovery feed", user)
		case gone.ID.String():
			t.Error("a deleted account is in the discovery feed")
		}
	}
	if !found {
		t.Fatal("the other user is not in the discovery feed")
	}

	noLeak("a profile by id", get("/users/profile/"+other.ID.String()).(map[string]any))

	own := get("/users/profile").(map[string]any)
	for _, key := range []string{"email", "date_of_birth", "latitude", "longitude"} {
		if own[key] == nil {
			t.Errorf("the own profile lacks %s", key)
		}
	}
}
