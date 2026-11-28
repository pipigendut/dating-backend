package v1

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
	"github.com/pipigendut/dating-backend/internal/services"
)

type rawConfigs map[string]string

func (r rawConfigs) Raw(key string) string { return r[key] }

func TestGetPage(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := NewPageHandler(rawConfigs{services.ConfigHelpPage: `"<h1>Help</h1>"`, "email_provider": `"resend"`})
	r := gin.New()
	r.GET("/pages/:key", h.GetPage)

	get := func(key string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/pages/"+key, nil))
		return w
	}

	w := get(services.ConfigHelpPage)
	var body struct {
		Data PageResponse `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK || body.Data.HTML != "<h1>Help</h1>" {
		t.Fatalf("help page: %d %s", w.Code, w.Body)
	}
	// Other configs are not pages.
	if w = get("email_provider"); w.Code != http.StatusNotFound {
		t.Fatalf("another config: %d", w.Code)
	}
}
