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
	"github.com/pipigendut/dating-backend/internal/repository/impl"
	"github.com/pipigendut/dating-backend/internal/services"
	"github.com/pipigendut/dating-backend/internal/testdb"
)

type fixedURL struct{}

func (fixedURL) MediaURL(m *entities.Media) string {
	return "https://cdn.example.test/" + m.ID.String()
}

// The app reports each announcement it shows; repeating the report is
// harmless, and the announcement is then no longer due.
func TestAnnouncementEndpoints(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testdb.Open(t)
	email := "ann-" + uuid.NewString()[:8] + "@example.test"
	u := &entities.User{Email: &email, FullName: "Ann", Status: entities.UserStatusActive, DateOfBirth: time.Date(1995, 1, 1, 0, 0, 0, 0, time.UTC)}
	u.ID = uuid.New()
	if err := impl.NewUserRepo(db).CreateWithRelations(u); err != nil {
		t.Fatal(err)
	}
	label, target := "See events", "app://events"
	a := &entities.Announcement{Title: "News", Body: "Body", CTALabel: &label, CTATarget: &target,
		Frequency: entities.AnnouncementOnce, Audience: entities.AnnouncementAll, IsActive: true}
	a.ID = uuid.New()
	if err := db.Create(a).Error; err != nil {
		t.Fatal(err)
	}

	h := NewAnnouncementHandler(services.NewAnnouncementService(impl.NewAnnouncementRepository(db)), fixedURL{})
	r := gin.New()
	r.Use(func(c *gin.Context) { c.Set("userID", u.ID) })
	r.GET("/announcements", h.ListAnnouncements)
	r.POST("/announcements/:id/seen", h.MarkAnnouncementSeen)
	call := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		return w
	}
	list := func() []map[string]any {
		w := call(http.MethodGet, "/announcements")
		var body struct{ Data []map[string]any }
		if w.Code != http.StatusOK || json.Unmarshal(w.Body.Bytes(), &body) != nil {
			t.Fatalf("list: %d %s", w.Code, w.Body)
		}
		var mine []map[string]any
		for _, item := range body.Data {
			if item["id"] == a.ID.String() {
				mine = append(mine, item)
			}
		}
		return mine
	}

	items := list()
	if len(items) != 1 || items[0]["title"] != "News" || items[0]["cta_target"] != "app://events" || items[0]["image_url"] != nil {
		t.Fatalf("listed = %v", items)
	}
	for i := 0; i < 2; i++ {
		if w := call(http.MethodPost, "/announcements/"+a.ID.String()+"/seen"); w.Code != http.StatusNoContent {
			t.Fatalf("seen #%d: %d %s", i+1, w.Code, w.Body)
		}
	}
	if items := list(); len(items) != 0 {
		t.Fatalf("still listed after being seen: %v", items)
	}
	if w := call(http.MethodPost, "/announcements/"+uuid.NewString()+"/seen"); w.Code != http.StatusNotFound {
		t.Fatalf("an unknown announcement: %d", w.Code)
	}
	if w := call(http.MethodPost, "/announcements/nope/seen"); w.Code != http.StatusBadRequest {
		t.Fatalf("a bad id: %d", w.Code)
	}
}
