package v1

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestPageReadsLimitAndOffset(t *testing.T) {
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		query               string
		wantOK              bool
		wantLimit, wantOffs int
	}{
		{"", true, 20, 0},
		{"?limit=5&offset=40", true, 5, 40},
		{"?limit=50", true, 50, 0},
		{"?limit=0", false, 0, 0},
		{"?limit=51", false, 0, 0},
		{"?limit=abc", false, 0, 0},
		{"?offset=-1", false, 0, 0},
		{"?offset=x", false, 0, 0},
	} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/swipe/likes"+tc.query, nil)
		limit, offset, ok := page(c, 20, 50)
		if ok != tc.wantOK || limit != tc.wantLimit || offset != tc.wantOffs {
			t.Errorf("%q: got %d, %d, %v; want %d, %d, %v", tc.query, limit, offset, ok, tc.wantLimit, tc.wantOffs, tc.wantOK)
		}
		if !tc.wantOK && w.Code != http.StatusBadRequest {
			t.Errorf("%q: status %d, want 400", tc.query, w.Code)
		}
	}
}
